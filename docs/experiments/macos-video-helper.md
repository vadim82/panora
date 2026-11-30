# macOS video helper experiment

This is the scratch helper used in the [video feasibility trial](../verification.md#local-video-feasibility-experiment). It is not a Panora backend. Extract and compile it using the commands in that trial record.

```swift
import AppKit
import AVFoundation
import QuartzCore
import CoreGraphics

final class VideoView: NSView {
    override func makeBackingLayer() -> CALayer { AVPlayerLayer() }
    override var wantsUpdateLayer: Bool { true }
}

final class Delegate: NSObject, NSApplicationDelegate {
    var window: NSWindow!
    var player: AVQueuePlayer!
    var looper: AVPlayerLooper!
    var timer: Timer!
    func applicationDidFinishLaunching(_ notification: Notification) {
        guard CommandLine.arguments.count == 2, let screen = NSScreen.main else { NSApp.terminate(nil); return }
        let url = URL(fileURLWithPath: CommandLine.arguments[1])
        player = AVQueuePlayer()
        player.isMuted = true
        looper = AVPlayerLooper(player: player, templateItem: AVPlayerItem(url: url))
        let view = VideoView(frame: screen.frame)
        view.wantsLayer = true
        let layer = view.layer as! AVPlayerLayer
        layer.player = player
        layer.videoGravity = .resizeAspectFill
        window = NSWindow(contentRect: screen.frame, styleMask: .borderless, backing: .buffered, defer: false, screen: screen)
        // Public Core Graphics API, but Apple does not recommend it for applications.
        window.level = NSWindow.Level(rawValue: Int(CGWindowLevelForKey(.desktopWindow)) + 1)
        window.ignoresMouseEvents = true
        window.contentView = view
        window.orderBack(nil)
        player.play()
        timer = Timer.scheduledTimer(withTimeInterval: 1, repeats: true) { [weak self] _ in
            guard let self = self else { return }
            print("loops=\(self.looper.loopCount) looperStatus=\(self.looper.status.rawValue) playerStatus=\(self.player.status.rawValue) error=\(String(describing: self.looper.error))")
            fflush(stdout)
        }
    }
    func applicationWillTerminate(_ notification: Notification) {
        timer?.invalidate()
        looper?.disableLooping()
        player?.pause()
        player?.removeAllItems()
        window?.orderOut(nil)
    }
}
let app = NSApplication.shared
app.setActivationPolicy(.accessory)
let delegate = Delegate()
app.delegate = delegate
app.run()
```
