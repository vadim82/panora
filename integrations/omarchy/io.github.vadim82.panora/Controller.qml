import QtQuick
import Quickshell.Io
import "Model.js" as Model

Item {
    id: root
    property string executable: "panora"
    property string uiExecutable: ""
    property string socket: ""
    property bool previewWanted: false
    property var snapshot: Model.disconnected()
    property var detailImage: null
    property string detailKey: ""
    property var flow: null
    property string flowKey: ""
    property double flowReadAt: 0
    property int quickRetries: 0
    property int previewGeneration: 0
    property string actionError: ""
    property var imageResult: null
    property bool actionInFlight: false
    property string pendingAction: ""
    property string pendingInstance: ""
    property string pendingImageKey: ""
    property int generation: 0
    property bool ready: false
    property string requestKind: "snapshot"
    property int requestGeneration: 0
    property bool requestPreview: false
    property bool requestFlow: false
    property int requestPreviewGeneration: 0
    property string response: ""
    property bool outputInvalid: false
    property int diagnosticBytes: 0
    readonly property string currentKey: Model.imageKey(snapshot)
    readonly property var displayedImage: detailImage
    readonly property string currentFlowKey: currentKey && snapshot.flow_revision
        ? currentKey + "/" + snapshot.flow_revision : ""
    readonly property bool showFlow: previewWanted && !actionError && !!flow && flowKey === currentFlowKey
    readonly property var previousPreview: showFlow ? flow.previous : null
    readonly property var nextPreview: showFlow ? flow.next : null
    readonly property bool observing: process.running

    function validSettings() {
        return executable.length > 0 && executable.length <= 4096 && executable.indexOf("\0") < 0
            && socket.length <= 4096 && socket.indexOf("\0") < 0;
    }
    function argumentsFor(action, preview) {
        var args = action ? [root.executable, action, "--json"] : [root.executable, "shell", "snapshot"];
        if (action === "stop" && root.uiExecutable) args = [root.uiExecutable, "--quit"];
        if (Model.isImageAction(action))
            args = [root.executable, "shell", "image-action", action,
                "--history", snapshot.image.history_id, "--image-id", snapshot.image.id];
        if (action) args.push("--instance", root.pendingInstance);
        if (root.socket) args.push("--socket", root.socket);
        if (!action && preview) args.push(requestFlow ? "--cover-flow" : "--preview");
        return args;
    }
    function begin(action, preview) {
        if (process.running || !validSettings()) return false;
        requestKind = action || "snapshot";
        requestGeneration = generation;
        requestPreview = preview;
        requestFlow = preview && !!currentFlowKey;
        requestPreviewGeneration = previewGeneration;
        response = "";
        outputInvalid = false;
        diagnosticBytes = 0;
        process.command = argumentsFor(action, preview);
        process.running = true;
        deadline.restart();
        return true;
    }
    function refresh() {
        if (ready && !process.running) begin("", false);
    }
    function retryPreview() {
        retryTimer.stop();
        quickRetries = 0;
        detailKey = "";
        clearFlow();
        actionError = "";
        imageResult = null;
        refresh();
    }
    function act(action) {
        if (actionInFlight || !Model.allowed(snapshot, action)) return;
        actionInFlight = true;
        pendingAction = action;
        pendingInstance = snapshot.instance_id;
        pendingImageKey = Model.isImageAction(action) ? currentKey : "";
        imageResult = null;
        // Reconcile the service identity before issuing one explicit action.
        refresh();
    }
    function clearFlow() {
        flow = null;
        flowKey = "";
        flowReadAt = 0;
    }
    function reset() {
        retryTimer.stop();
        generation++;
        pendingAction = "";
        pendingInstance = "";
        pendingImageKey = "";
        actionInFlight = false;
        imageResult = null;
        detailImage = null;
        detailKey = "";
        snapshot = Model.disconnected();
        clearFlow();
        if (process.running) process.signal(9);
        else Qt.callLater(refresh);
    }
    function accept(value) {
        if (value.connected) {
            var key = Model.imageKey(value);
            if (Model.previewKey(value) !== Model.previewKey(snapshot)) {
                retryTimer.stop();
                quickRetries = 0;
                imageResult = null;
                detailImage = value.image || null;
                detailKey = "";
            }
            if (value.image && value.image.preview_state !== "not_requested") {
                detailImage = Model.retainPreview(value.image, detailImage);
                detailKey = value.preview_retry ? "" : key;
            }
            if (!value.image) detailImage = null;
        }
        // Disconnection keeps only explicitly labeled last-known image data.
        var newFlow = value.flow;
        delete value.flow;
        snapshot = value;
        if (flowKey !== currentFlowKey) clearFlow();
        if (newFlow) {
            if (flow && flowKey === currentFlowKey) {
                if (newFlow.previous_retry && !newFlow.previous) newFlow.previous = flow.previous;
                if (newFlow.next_retry && !newFlow.next) newFlow.next = flow.next;
            }
            flow = newFlow;
            flowKey = currentFlowKey;
            flowReadAt = Date.now();
        }
    }
    function finished(code) {
        deadline.stop();
        if (requestGeneration !== generation) {
            Qt.callLater(refresh);
            return;
        }
        if (requestKind !== "snapshot") {
            actionInFlight = false;
            if (Model.isImageAction(requestKind)) {
                imageResult = Model.imageActionOutcome(code === 0 && !outputInvalid ? response : "", pendingInstance, requestKind);
            } else {
                actionError = code === 0 && !outputInvalid && Model.actionSucceeded(response, pendingInstance, requestKind) ? "" : "actionUnconfirmed";
                if (actionError) clearFlow();
            }
            Qt.callLater(refresh);
            return;
        }
        if (requestPreview && requestPreviewGeneration !== previewGeneration) {
            response = "";
            Qt.callLater(refresh);
            return;
        }
        var value = code === 0 && !outputInvalid ? Model.parse(response, requestFlow) : null;
        response = "";
        accept(value || Model.disconnected());
        if (requestPreview) {
            retryTimer.stop();
            if (!snapshot.preview_retry) quickRetries = 0;
            else if (previewWanted && !pendingAction && quickRetries < 2) {
                retryTimer.interval = quickRetries++ === 0 ? 150 : 300;
                retryTimer.start();
            }
        }
        if (pendingAction) {
            var action = pendingAction;
            pendingAction = "";
            if (snapshot.instance_id === pendingInstance && Model.allowed(snapshot, action) &&
                (!pendingImageKey || currentKey === pendingImageKey)) {
                begin(action, false);
            } else {
                actionInFlight = false;
                if (Model.isImageAction(action))
                    imageResult = {key: currentKey !== pendingImageKey ? "imageChanged" : "imageActionBusy"};
                else actionError = "actionUnconfirmed";
            }
        } else if (!requestPreview && previewWanted && currentKey &&
                   (detailKey !== currentKey || (currentFlowKey && !actionError &&
                    (flowKey !== currentFlowKey || Date.now() - flowReadAt >= 10000)))) {
            begin("", true);
        }
    }
    onSocketChanged: if (ready) reset()
    onExecutableChanged: if (ready) reset()
    onUiExecutableChanged: if (ready) reset()
    onPreviewWantedChanged: {
        previewGeneration++;
        retryTimer.stop();
        if (previewWanted) retryPreview();
        else {
            clearFlow();
            if (requestPreview && process.running) process.signal(9);
        }
    }
    Component.onCompleted: { ready = true; Qt.callLater(refresh); }
    Component.onDestruction: { if (process.running) process.signal(9); }

    Process {
        id: process
        stdout: SplitParser {
            // Empty marker emits arbitrary read chunks rather than buffering an
            // unbounded line. Reject before retaining more than the JSON cap.
            splitMarker: ""
            onRead: function(data) {
                if (root.outputInvalid) return;
                if (data.length > Model.snapshotLimit(root.requestFlow) - root.response.length) {
                    root.outputInvalid = true;
                    root.response = "";
                    process.signal(9);
                } else root.response += data;
            }
        }
        stderr: SplitParser {
            splitMarker: ""
            onRead: function(data) {
                // Drain diagnostics without retaining or displaying provider text.
                root.diagnosticBytes += data.length;
                if (root.diagnosticBytes > 65536) {
                    root.outputInvalid = true;
                    root.response = "";
                    process.signal(9);
                }
            }
        }
        onExited: function(code, status) { root.finished(status === 0 ? code : -1); }
    }
    Timer {
        id: retryTimer
        onTriggered: if (root.previewWanted && root.currentKey && !root.actionInFlight && !process.running)
            root.begin("", true)
    }
    Timer {
        id: deadline
        interval: root.requestKind !== "snapshot" ? 35000 : 7500
        onTriggered: {
            if (!Model.isImageAction(root.requestKind))
                root.actionError = root.requestKind !== "snapshot" ? "actionUnconfirmed" : "";
            root.outputInvalid = true;
            root.response = "";
            process.signal(9);
        }
    }
    Timer {
        // This observes status only; playback scheduling stays in the service.
        interval: root.previewWanted ? 2000 : 5000
        running: root.ready
        repeat: true
        onTriggered: root.refresh()
    }
}
