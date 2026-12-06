// Build: xcrun swiftc -sdk "$(xcrun --show-sdk-path)" tools/macos-wallpaper.swift -o bin/panora-macos-wallpaper
import AppKit
import AVFoundation
import ImageIO

func fail(_ message: String) -> Never {
    FileHandle.standardError.write(Data((message + "\n").utf8))
    exit(1)
}

struct PixelSize {
    let width: Int
    let height: Int
}

func backingPixelSize(_ screen: NSScreen) -> PixelSize {
    let size = screen.convertRectToBacking(screen.frame).size
    guard size.width.isFinite, size.height.isFinite, size.width > 0,
          size.height > 0, size.width <= 32768, size.height <= 32768 else {
        fail("invalid display backing geometry")
    }
    return PixelSize(width: Int(size.width.rounded()), height: Int(size.height.rounded()))
}

func imagePixelSize(_ url: URL) -> PixelSize? {
    // Read metadata without decoding pixels. Orientations 5–8 swap the axes.
    let options = [kCGImageSourceShouldCache: false] as CFDictionary
    guard let source = CGImageSourceCreateWithURL(url as CFURL, options),
          let properties = CGImageSourceCopyPropertiesAtIndex(source, 0, options) as? [CFString: Any],
          let width = properties[kCGImagePropertyPixelWidth] as? Int,
          let height = properties[kCGImagePropertyPixelHeight] as? Int,
          width > 0, height > 0 else {
        return nil
    }
    let orientation = properties[kCGImagePropertyOrientation] as? Int ?? 1
    return (5...8).contains(orientation) ? PixelSize(width: height, height: width) : PixelSize(width: width, height: height)
}

func fitWithoutEnlargement(_ image: PixelSize, within screen: PixelSize) -> NSImageScaling {
    // NSWorkspace does not support NSImageScaling.scaleProportionallyDown.
    // Its supported proportional fit can only shrink if either axis is larger.
    if image.width <= screen.width && image.height <= screen.height {
        return .scaleNone
    }
    return .scaleProportionallyUpOrDown
}

func restrictedVideoAsset(_ path: String) -> AVURLAsset {
    AVURLAsset(url: URL(fileURLWithPath: path), options: [
        AVURLAssetReferenceRestrictionsKey: AVAssetReferenceRestrictions.forbidAll.rawValue,
        AVURLAssetShouldSupportAliasDataReferencesKey: false,
        AVURLAssetOverrideMIMETypeKey: "video/mp4",
    ])
}

func inspectVideo(_ path: String, edge: Int) async throws {
    let file = try FileHandle(forReadingFrom: URL(fileURLWithPath: path))
    defer { try? file.close() }
    guard let header = try file.read(upToCount: 12), header.count == 12,
          header[4..<8].elementsEqual("ftyp".utf8), !header[8..<12].elementsEqual("qt  ".utf8) else {
        fail("video must be an MP4 container")
    }

    let asset = restrictedVideoAsset(path)
    let tracks = try await asset.load(.tracks)
    guard tracks.count == 1, tracks[0].mediaType == .video else {
        fail("video must contain one H.264 track without audio")
    }
    let formats = try await tracks[0].load(.formatDescriptions)
    guard let first = formats.first,
          formats.allSatisfy({ CMFormatDescriptionGetMediaSubType($0) == kCMVideoCodecType_H264 }) else {
        fail("video must contain one H.264 track without audio")
    }
    let size = CMVideoFormatDescriptionGetDimensions(first)
    guard formats.allSatisfy({ format in
        let dimensions = CMVideoFormatDescriptionGetDimensions(format)
        return dimensions.width > 0 && dimensions.height > 0 &&
            Int64(dimensions.width) * Int64(dimensions.height) <= 64_000_000
    }) else {
        fail("invalid MP4 dimensions")
    }
    let duration = try await asset.load(.duration).seconds
    guard duration.isFinite, duration > 0 else { fail("invalid MP4 duration") }

    let generator = AVAssetImageGenerator(asset: asset)
    generator.maximumSize = CGSize(width: edge, height: edge)
    let frame = try await generator.image(at: .zero).image
    let data = NSMutableData()
    guard let png = CGImageDestinationCreateWithData(data, "public.png" as CFString, 1, nil) else {
        fail("could not create a video poster")
    }
    CGImageDestinationAddImage(png, frame, nil)
    guard CGImageDestinationFinalize(png), data.length <= 2 << 20 else { fail("could not encode a video poster") }
    var width = UInt32(size.width).bigEndian
    var height = UInt32(size.height).bigEndian
    let output = FileHandle.standardOutput
    output.write(Data(bytes: &width, count: 4))
    output.write(Data(bytes: &height, count: 4))
    output.write(data as Data)
}

final class VideoWallpaperWindow: NSWindow {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
}

final class VideoWallpaperSurface {
    let window: VideoWallpaperWindow
    let player = AVQueuePlayer()
    let layer: AVPlayerLayer
    let looper: AVPlayerLooper
    let readinessDeadline = ProcessInfo.processInfo.systemUptime + 4
    var shown = false

    init(screen: NSScreen, asset: AVURLAsset, level: NSWindow.Level) {
        let content = CGRect(origin: .zero, size: screen.frame.size)
        window = VideoWallpaperWindow(contentRect: content, styleMask: .borderless,
                                      backing: .buffered, defer: false, screen: screen)
        window.level = level
        window.collectionBehavior = [.canJoinAllSpaces, .stationary, .ignoresCycle, .fullScreenNone]
        window.ignoresMouseEvents = true
        window.canHide = false
        window.hasShadow = false
        window.animationBehavior = .none
        window.backgroundColor = .black

        player.isMuted = true
        player.preventsDisplaySleepDuringVideoPlayback = false
        layer = AVPlayerLayer(player: player)
        layer.videoGravity = .resizeAspectFill
        let view = NSView(frame: content)
        view.wantsLayer = true
        layer.frame = view.bounds
        layer.autoresizingMask = [.layerWidthSizable, .layerHeightSizable]
        view.layer?.addSublayer(layer)
        window.contentView = view
        looper = AVPlayerLooper(player: player, templateItem: AVPlayerItem(asset: asset))
        player.play()
    }

    func close() {
        window.orderOut(nil)
        looper.disableLooping()
        player.pause()
        player.removeAllItems()
    }
}

// A horizontal sweep gives the union of the clipped window rectangles.
func coveredArea(_ windows: [CGRect], in display: CGRect) -> CGFloat {
    let clipped = windows.map { $0.intersection(display) }
        .filter { !$0.isNull && !$0.isEmpty }.sorted { $0.minY < $1.minY }
    let edges = Set(clipped.flatMap { [$0.minX, $0.maxX] }).sorted()
    var total: CGFloat = 0
    for (left, right) in zip(edges, edges.dropFirst()) {
        var bottom = display.minY
        for rect in clipped where rect.minX <= left && right <= rect.maxX {
            let top = max(bottom, rect.minY)
            if rect.maxY > top {
                total += (right - left) * (rect.maxY - top)
                bottom = rect.maxY
            }
        }
    }
    return total
}

final class VideoWallpaper: NSObject, NSApplicationDelegate {
    private let asset: AVURLAsset
    private let level: NSWindow.Level
    private var threshold: Int
    private var surfaces: [CGDirectDisplayID: VideoWallpaperSurface] = [:]
    private var sampleTimer: Timer?
    private var coveragePaused = false
    private var awake = true
    private var sessionActive = true
    private var acknowledged = false
    private var observers: [(NotificationCenter, NSObjectProtocol)] = []

    init(asset: AVURLAsset, threshold: Int, level: NSWindow.Level) {
        self.asset = asset
        self.threshold = threshold
        self.level = level
    }

    func applicationDidFinishLaunching(_ notification: Notification) {
        guard !NSScreen.screens.isEmpty else { fail("no connected screens for video wallpaper") }
        reconcileDisplays()
        guard !surfaces.isEmpty else { fail("no usable displays for video wallpaper") }
        let workspace = NSWorkspace.shared.notificationCenter
        observe(NotificationCenter.default, NSApplication.didChangeScreenParametersNotification) { [weak self] in
            self?.reconcileDisplays()
        }
        for name in [NSWorkspace.willSleepNotification, NSWorkspace.screensDidSleepNotification] {
            observe(workspace, name) { [weak self] in self?.awake = false; self?.applyPlaybackPolicy() }
        }
        for name in [NSWorkspace.didWakeNotification, NSWorkspace.screensDidWakeNotification] {
            observe(workspace, name) { [weak self] in self?.awake = true; self?.reconcileDisplays() }
        }
        observe(workspace, NSWorkspace.sessionDidResignActiveNotification) { [weak self] in
            self?.sessionActive = false
            self?.applyPlaybackPolicy()
        }
        observe(workspace, NSWorkspace.sessionDidBecomeActiveNotification) { [weak self] in
            self?.sessionActive = true
            self?.reconcileDisplays()
        }
        observe(workspace, NSWorkspace.activeSpaceDidChangeNotification) { [weak self] in
            self?.applyPlaybackPolicy()
        }
        DispatchQueue.global(qos: .utility).async { [weak self] in
            let input = FileHandle.standardInput
            while let data = try? input.read(upToCount: 1), let latest = data.first, latest <= 100 {
                DispatchQueue.main.async { [weak self] in
                    self?.threshold = Int(latest)
                    self?.applyPlaybackPolicy()
                }
            }
            DispatchQueue.main.async { NSApp.terminate(nil) }
        }
    }

    private func observe(_ center: NotificationCenter, _ name: Notification.Name, _ run: @escaping () -> Void) {
        let token = center.addObserver(forName: name, object: nil, queue: .main) { _ in run() }
        observers.append((center, token))
    }

    private func reconcileDisplays() {
        let screens = NSScreen.screens.compactMap { screen -> (CGDirectDisplayID, NSScreen)? in
            guard let number = screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber else {
                return nil
            }
            return (number.uint32Value, screen)
        }
        let ids = Set(screens.map { $0.0 })
        for id in surfaces.keys.filter({ !ids.contains($0) }) {
            surfaces.removeValue(forKey: id)?.close()
        }
        for (id, screen) in screens {
            if let surface = surfaces[id] {
                if surface.window.frame != screen.frame { surface.window.setFrame(screen.frame, display: true) }
            } else {
                surfaces[id] = VideoWallpaperSurface(screen: screen, asset: asset, level: level)
            }
        }
        scheduleSample()
        applyPlaybackPolicy()
    }

    private func scheduleSample() {
        sampleTimer?.invalidate()
        let pending = surfaces.values.contains { !$0.shown }
        sampleTimer = Timer.scheduledTimer(withTimeInterval: pending ? 0.1 : 1.5, repeats: true) { [weak self] _ in
            self?.sample()
        }
    }

    private func sample() {
        let now = ProcessInfo.processInfo.systemUptime
        let failed = surfaces.filter { _, surface in
            surface.looper.status == .failed || surface.player.status == .failed ||
                (!surface.shown && now >= surface.readinessDeadline)
        }
        if !failed.isEmpty {
            if !acknowledged || failed.count == surfaces.count {
                NSApp.terminate(nil)
                return
            }
            for id in failed.keys { surfaces.removeValue(forKey: id)?.close() }
            scheduleSample()
        }
        let pending = surfaces.values.filter { !$0.shown }
        if !pending.isEmpty {
            guard pending.allSatisfy({ $0.layer.isReadyForDisplay }) else { return }
            for surface in pending {
                surface.window.orderFrontRegardless()
                surface.shown = true
            }
            if !acknowledged {
                FileHandle.standardOutput.write(Data("ready\n".utf8))
                acknowledged = true
            }
            scheduleSample()
        }
        applyPlaybackPolicy()
    }

    private func applyPlaybackPolicy() {
        let online = surfaces.filter { CGDisplayIsAsleep($0.key) == 0 }
        if threshold == 0 {
            coveragePaused = false
        } else if awake, sessionActive, !online.isEmpty, acknowledged {
            let options: CGWindowListOption = [.optionOnScreenOnly, .excludeDesktopElements]
            let information = CGWindowListCopyWindowInfo(options, kCGNullWindowID) as? [[String: Any]]
            let rectangles = information?.compactMap { entry -> CGRect? in
                guard entry[kCGWindowLayer as String] as? Int == 0,
                      (entry[kCGWindowAlpha as String] as? Double ?? 0) >= 0.99,
                      let bounds = entry[kCGWindowBounds as String] as? [String: Any] else { return nil }
                return CGRect(dictionaryRepresentation: bounds as CFDictionary)
            }
            if let rectangles, rectangles.count <= 256 {
                let limit = CGFloat(coveragePaused ? max(1, threshold - 3) : threshold)
                coveragePaused = online.keys.allSatisfy { id in
                    let display = CGDisplayBounds(id)
                    return !display.isEmpty && 100 * coveredArea(rectangles, in: display) >= limit * display.width * display.height
                }
            } else {
                coveragePaused = false
            }
        }
        for (id, surface) in surfaces {
            // Prime a new surface even when already covered so it can show a first frame.
            let play = awake && sessionActive && online[id] != nil && (!surface.shown || !coveragePaused)
            if play {
                if surface.player.rate == 0 { surface.player.play() }
            } else if surface.player.rate != 0 {
                surface.player.pause()
            }
        }
    }

    func applicationWillTerminate(_ notification: Notification) {
        sampleTimer?.invalidate()
        for (center, token) in observers { center.removeObserver(token) }
        for surface in surfaces.values { surface.close() }
    }
}

// A command-line Swift entry point executes AppKit desktop calls on the main thread.
let args = Array(CommandLine.arguments.dropFirst())
if args.count == 3, args[0] == "video-info", args[1].hasPrefix("/"),
   let edge = Int(args[2]), (1...512).contains(edge) {
    Task {
        do { try await inspectVideo(args[1], edge: edge) }
        catch { fail("could not inspect or decode the local MP4") }
        exit(0)
    }
    dispatchMain()
}
if args.count == 3, args[0] == "play-video", args[1].hasPrefix("/"),
   let threshold = Int(args[2]), (0...100).contains(threshold) {
    if Bundle.main.bundleURL.pathExtension == "app" && Bundle.main.bundleIdentifier != "org.panora.space-observer" {
        fail("the video renderer must run from its dedicated helper bundle")
    }
    let desktop = Int(CGWindowLevelForKey(.desktopWindow))
    let desktopIcons = Int(CGWindowLevelForKey(.desktopIconWindow))
    guard desktopIcons - 1 > desktop else { fail("no window level below desktop icons") }
    let app = NSApplication.shared
    guard app.setActivationPolicy(.accessory) else { fail("could not initialize the desktop video renderer") }
    let renderer = VideoWallpaper(asset: restrictedVideoAsset(args[1]), threshold: threshold,
                                  level: NSWindow.Level(rawValue: desktopIcons - 1))
    app.delegate = renderer
    withExtendedLifetime(renderer) { app.run() }
    exit(0)
}
guard args == ["probe"] || args == ["geometry"] || args == ["watch-spaces"] || (args.count == 4 && args[0] == "set") else {
    fail("usage: panora-macos-wallpaper probe | geometry | watch-spaces | set PATH contain|crop true|false | video-info PATH EDGE | play-video PATH COVERAGE")
}
if args == ["watch-spaces"] {
    // Real workspace events require AppKit initialization; a Foundation run loop
    // alone receives synthetic notifications but misses actual Space changes.
    // The packaged observer has its own background-only bundle so AppKit cannot
    // register it as Panora and intercept Finder/Dock reopen events.
    if Bundle.main.bundleURL.pathExtension == "app" && Bundle.main.bundleIdentifier != "org.panora.space-observer" {
        fail("the Space observer must run from its dedicated helper bundle")
    }
    let app = NSApplication.shared
    app.setActivationPolicy(.prohibited)
    let workspace = NSWorkspace.shared
    var pending: DispatchWorkItem?
    func notifyChange(_ note: Notification) {
        pending?.cancel()
        let event = DispatchWorkItem {
            FileHandle.standardOutput.write(Data("changed\n".utf8))
        }
        pending = event
        // Give nearby notifications a short window to coalesce before refresh.
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.025, execute: event)
    }
    let observers = [
        workspace.notificationCenter.addObserver(forName: NSWorkspace.activeSpaceDidChangeNotification,
                                                  object: nil, queue: .main, using: notifyChange),
        workspace.notificationCenter.addObserver(forName: NSWorkspace.didWakeNotification,
                                                  object: nil, queue: .main, using: notifyChange),
        NotificationCenter.default.addObserver(forName: NSApplication.didChangeScreenParametersNotification,
                                               object: nil, queue: .main, using: notifyChange),
    ]
    // The reader bounds startup separately from the observer's service lifetime.
    FileHandle.standardOutput.write(Data("ready\n".utf8))
    withExtendedLifetime(observers) { app.run() }
    exit(0)
}
let workspace = NSWorkspace.shared
let screens = NSScreen.screens
guard !screens.isEmpty else { fail("no connected screens in this desktop session") }
if args == ["geometry"] {
    // Read-only backing-store pixels, already oriented in AppKit screen space.
    // This is the full frame, including areas occupied by the menu bar and Dock.
    guard screens.count <= 32 else { fail("display count exceeds 32") }
    let displays: [[String: Any]] = screens.enumerated().map { index, screen in
        let size = backingPixelSize(screen)
        let identifier = (screen.deviceDescription[NSDeviceDescriptionKey("NSScreenNumber")] as? NSNumber)?.stringValue ?? String(index)
        return ["name": "\(screen.localizedName) (\(identifier))",
                "width": size.width, "height": size.height,
                "scale": Double(screen.backingScaleFactor), "transform": 0]
    }
    do {
        let data = try JSONSerialization.data(withJSONObject: displays, options: [.sortedKeys])
        FileHandle.standardOutput.write(data)
        FileHandle.standardOutput.write(Data("\n".utf8))
    } catch { fail("could not encode display geometry") }
    exit(0)
}
if args == ["probe"] {
    // Read-only: query the desktop service without setting or refreshing anything.
    guard screens.allSatisfy({ workspace.desktopImageURL(for: $0) != nil }) else {
        fail("desktop image service is unavailable for a connected screen")
    }
    print("ready")
    exit(0)
}
guard args[1].hasPrefix("/"), ["contain", "crop"].contains(args[2]),
      ["true", "false"].contains(args[3]), !(args[2] == "crop" && args[3] == "true") else {
    fail("invalid wallpaper path or display options")
}
let url = URL(fileURLWithPath: args[1])
guard FileManager.default.isReadableFile(atPath: url.path) else {
    fail("wallpaper image is not readable")
}
let crop = args[2] == "crop"
let imageSize: PixelSize?
if crop || args[3] == "true" {
    imageSize = nil
} else {
    guard let size = imagePixelSize(url) else { fail("could not read wallpaper image dimensions") }
    imageSize = size
}
let displayOptions: [[NSWorkspace.DesktopImageOptionKey: Any]] = screens.map { screen in
    let scale = imageSize.map { fitWithoutEnlargement($0, within: backingPixelSize(screen)) } ?? .scaleProportionallyUpOrDown
    return [.imageScaling: scale.rawValue, .allowClipping: crop, .fillColor: NSColor.black]
}
for (index, (screen, options)) in zip(screens, displayOptions).enumerated() {
    do {
        try workspace.setDesktopImageURL(url, for: screen, options: options)
    } catch {
        // Earlier screens may already have changed; this operation is not atomic.
        fail("screen \(index + 1) failed (\(index) earlier screens may already have changed): \(error.localizedDescription)")
    }
}
print("ok")
