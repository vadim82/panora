import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';
const source=readFileSync(new URL('../io.github.vadim82.panora/Model.js',import.meta.url),'utf8').replace(/^\.pragma library\n/,'');
const model=vm.createContext({});vm.runInContext(source,model);
assert.equal(model.executablePath('/trusted path/panora'), '/trusted path/panora');
for (const path of ['panora', './panora', '/', '/trusted/panora\0ignored', '/trusted/panora\nignored', '/' + 'a'.repeat(4096), 42, undefined]) {
    assert.equal(model.executablePath(path), '');
}
const snapshot={version:1,connected:true,instance_id:'one',paused:true,busy:false,uncertain:false,setup_required:false,can_previous:true,warning:false,image:{id:'1',history_id:'history-one',title:'<img src="https://tracker.invalid">',origin:'local',preview_state:'not_requested'}};
assert.equal(model.parse(JSON.stringify({...snapshot, warning:true, warning_provider:'Wallhaven'})).warning_provider,'Wallhaven');
assert.equal(model.parse(JSON.stringify(snapshot)).warning_provider,'');
assert.equal(model.parse(JSON.stringify(snapshot)).image.title,snapshot.image.title);
assert.equal(model.allowed(snapshot,'next'),true);assert.equal(model.allowed(snapshot,'pause'),false);assert.equal(model.allowed(snapshot,'resume'),true);
assert.equal(model.allowed({...snapshot,uncertain:true},'resume'),false);assert.equal(model.allowed({...snapshot,uncertain:true},'next'),true);
for(const key of ['busy','setup_required'])assert.equal(model.allowed({...snapshot,[key]:true},'next'),false);
assert.equal(model.allowed({...snapshot,connected:false},'next'),false);
for(const raw of ['{', 'x'.repeat(3*1024*1024+1),JSON.stringify({...snapshot,version:2}),JSON.stringify({...snapshot,image:{...snapshot.image,id:'../private'}}),JSON.stringify({...snapshot,image:{...snapshot.image,preview_state:'available',data_uri:'https://tracker.invalid/a.png'}})])assert.equal(model.parse(raw),null);
assert.equal(model.parse(JSON.stringify({...snapshot,image:{...snapshot.image,preview_state:'available',data_uri:'data:image/png;base64,YQ=='}})).image.data_uri,'data:image/png;base64,YQ==');
assert.notEqual(model.imageKey(snapshot),model.imageKey({...snapshot,instance_id:'two'}));
assert.equal(model.actionSucceeded(JSON.stringify({version:1,instance_id:'one',paused:true,busy:false,uncertain:false}),'one'),true);
assert.equal(model.actionSucceeded('{"version":1,"instance_id":"two"}','one'),false);assert.equal(model.actionSucceeded('{','one'),false);
assert.equal(model.allowed({...snapshot,busy:true,setup_required:true},'stop'),true);
assert.equal(model.allowed({...snapshot,connected:false},'stop'),false);
assert.equal(model.actionSucceeded('{"version":1,"instance_id":"one","stopping":true}','one','stop'),true);
assert.equal(model.actionSucceeded('{"version":1,"instance_id":"other","stopping":true}','one','stop'),false);
assert.equal(model.actionSucceeded('{"version":1,"instance_id":"one","stopping":false}','one','stop'),false);
assert.equal(model.allowed(snapshot, 'save'), true);
assert.equal(model.allowed({...snapshot, image: undefined}, 'save'), false);
assert.equal(model.allowed({...snapshot, uncertain: true}, 'exclude'), false);
assert.equal(model.allowed({...snapshot, current_excluded: true}, 'exclude'), false);
assert.equal(model.parse(JSON.stringify({...snapshot, current_excluded: true})).current_excluded, true);
assert.equal(model.imageActionOutcome('{"version":1,"instance_id":"one","outcome":"saved"}', 'one', 'save').key, 'saved');
assert.equal(model.imageActionOutcome('{"version":1,"instance_id":"one","outcome":"saved"}', 'one', 'exclude').key, 'imageActionUnconfirmed');
assert.equal(model.imageActionOutcome('{"version":1,"instance_id":"two","outcome":"saved"}', 'one', 'save').key, 'imageActionUnconfirmed');
assert.equal(model.imageActionOutcome('{"version":1,"instance_id":"one","outcome":"save_folder"}', 'one', 'save').key, 'saveFolderRequired');
console.log('Shell model: action gates, unsupported/malformed/oversized payloads, safe text and identity checks passed.');

const dataURI = 'data:image/png;base64,YQ==';
const flowSnapshot = {...snapshot, flow_revision: 'a'.repeat(64), flow: {
    previous: {id: '2', history_id: 'history-two', data_uri: dataURI},
    next: {id: '3', data_uri: dataURI},
}};
assert.equal(model.parse(JSON.stringify(flowSnapshot)).flow, undefined);
assert.equal(model.parse(JSON.stringify(flowSnapshot), true).flow.previous.history_id, 'history-two');
assert.equal(model.parse(JSON.stringify(flowSnapshot), true).flow.next.history_id, '');
flowSnapshot.flow.next.data_uri = 'file:///private.png';
assert.equal(model.parse(JSON.stringify(flowSnapshot), true).flow.next, null);

assert.equal(model.aspectRatio(3840, 2160), '16:9');
assert.equal(model.aspectRatio(1440, 2560), '9:16');
assert.equal(model.aspectRatio(3440, 1440), '43:18');
assert.equal(model.aspectRatio(1920, 0), '');

const named = {...snapshot, image: {...snapshot.image, source_name: 'Night skies'}};
assert.equal(model.parse(JSON.stringify(named)).image.source_name, 'Night skies');

const pending = model.parse(JSON.stringify({...snapshot, preview_retry:true, image:{
    ...snapshot.image, preview_revision:'c'.repeat(64), preview_state:'unavailable', retry:true}}));
assert.equal(pending.preview_retry, true);
assert.equal(model.retainPreview(pending.image,{data_uri:dataURI}).data_uri,dataURI);
assert.notEqual(model.previewKey(pending),model.previewKey(snapshot));
const missed = model.parse(JSON.stringify({...snapshot, preview_retry:true,image:{
    ...snapshot.image,preview_state:'unavailable',retry:false}}));
assert.equal(model.retainPreview(missed.image,{data_uri:dataURI}).data_uri,undefined);
