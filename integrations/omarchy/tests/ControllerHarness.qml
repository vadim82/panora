import QtQuick
import Quickshell
import "../io.github.vadim82.panora"

Scope {
    id: test
    property string scenario: Quickshell.env("PANORA_SHELL_TEST_SCENARIO")
    property bool clicked: false
    property int elapsed: 0
    Controller {
        id: controller
        executable: Quickshell.env("PANORA_SHELL_TEST_EXECUTABLE")
        uiExecutable: Quickshell.env("PANORA_SHELL_TEST_UI_EXECUTABLE")
    }
    Timer {
        interval: 50
        running: true
        repeat: true
        onTriggered: {
            test.elapsed += 50;
            if (["oversized", "stderr-oversized"].indexOf(test.scenario) >= 0 && controller.outputInvalid && !controller.observing) {
                console.log("PANORA_TEST " + JSON.stringify({pass: controller.response.length === 0 && !controller.snapshot.connected, length: controller.response.length}));
                Qt.quit();
            } else if (test.scenario === "timeout" && test.elapsed >= 7500 && !controller.observing) {
                console.log("PANORA_TEST " + JSON.stringify({pass: controller.outputInvalid && !controller.snapshot.connected}));
                Qt.quit();
            } else if (test.scenario === "incomplete" && test.elapsed > 300 && !controller.observing) {
                console.log("PANORA_TEST " + JSON.stringify({pass: !controller.snapshot.connected}));
                Qt.quit();
            } else if (test.scenario === "preview-retry") {
                if (!test.clicked && controller.snapshot.connected && !controller.observing) {
                    test.clicked = true;
                    controller.previewWanted = true;
                } else if (test.clicked && controller.displayedImage && controller.displayedImage.data_uri) {
                    const available = controller.displayedImage.data_uri;
                    const busy = {connected:true,instance_id:"one",flow_revision:"a".repeat(64),
                        image:{id:"1",history_id:"history-1",preview_state:"unavailable",retry:true}};
                    controller.accept(busy);
                    const retained = controller.displayedImage.data_uri === available;
                    controller.accept({connected:true,instance_id:"two",flow_revision:busy.flow_revision,
                        image:{id:"1",history_id:"history-1",preview_state:"unavailable",retry:true}});
                    console.log("PANORA_TEST " + JSON.stringify({pass: test.elapsed < 1900 && retained && !controller.displayedImage.data_uri}));
                    Qt.quit();
                }
            } else if (test.scenario === "instance-change") {
                if (!test.clicked && controller.snapshot.connected && !controller.observing) {
                    test.clicked = true;
                    controller.act("next");
                } else if (test.clicked && !controller.actionInFlight && !controller.observing) {
                    console.log("PANORA_TEST " + JSON.stringify({pass: controller.snapshot.instance_id === "two" && controller.actionError === "actionUnconfirmed"}));
                    Qt.quit();
                }
            } else if (test.scenario === "action-malformed") {
                if (!test.clicked && controller.snapshot.connected && !controller.observing) {
                    test.clicked = true;
                    controller.act("next");
                } else if (test.clicked && !controller.actionInFlight && controller.actionError) {
                    console.log("PANORA_TEST " + JSON.stringify({pass: controller.actionError === "actionUnconfirmed"}));
                    Qt.quit();
                }
            } else if (test.scenario === "quit-desktop") {
                if (!test.clicked && controller.snapshot.connected && !controller.observing) {
                    test.clicked = true;
                    controller.act("stop");
                } else if (test.clicked && !controller.actionInFlight && !controller.observing) {
                    console.log("PANORA_TEST " + JSON.stringify({pass: controller.actionError === ""}));
                    Qt.quit();
                }
            } else if (test.scenario === "save-displayed" || test.scenario === "exclude-stale-image") {
                var save = test.scenario === "save-displayed";
                if (!test.clicked && controller.snapshot.image && !controller.observing) {
                    test.clicked = true;
                    controller.act(save ? "save" : "exclude");
                } else if (test.clicked && !controller.actionInFlight && controller.imageResult) {
                    console.log("PANORA_TEST " + JSON.stringify({
                        pass: controller.imageResult.key === (save ? "saved" : "imageChanged")
                    }));
                    Qt.quit();
                }
            }
            if (test.elapsed > (test.scenario === "timeout" ? 10000 : 4000)) {
                console.log("PANORA_TEST " + JSON.stringify({pass: false, reason: "timeout", scenario: test.scenario}));
                Qt.quit();
            }
        }
    }
}
