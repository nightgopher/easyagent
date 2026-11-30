import test from 'node:test';
import assert from 'node:assert/strict';
import { api } from './static/js/api.js';
import { ModelServicesSettings } from './static/js/provider-settings.js';

function setup() {
  const elements = new Map();
  globalThis.document = { getElementById(id) {
    if (!elements.has(id)) elements.set(id, { value: '', checked: false, disabled: false, textContent: '', classList: { toggle() {} } });
    return elements.get(id);
  } };
  return { settings: new ModelServicesSettings(), element: id => elements.get(id) };
}
const view = { asr_model: 'asr', asr_base_url: 'https://asr.example', asr_api_key_set: true,
  jev_model: 'jev', jev_base_url: 'https://jev.example', jev_api_key_set: false, jev_observe_triage: false };

test('load and save model services without exposing or overwriting keys', async () => {
  const { settings, element } = setup();
  api.get = async path => { assert.equal(path, '/settings/model-services'); return view; };
  let payload;
  api.put = async (path, body) => { assert.equal(path, '/settings/model-services'); payload = body; return { ...view, jev_observe_triage: true }; };
  await settings.update();
  assert.equal(settings.fields.disabled, false);
  assert.match(element('asr-api-key').placeholder, /已保存/);
  assert.equal(element('jev-observe-triage').checked, false);
  element('jev-observe-triage').checked = true;
  element('jev-api-key').value = 'new-key';
  element('asr-clear-key').checked = true;
  await settings.save();
  assert.deepEqual(payload, { asr_model: 'asr', asr_base_url: 'https://asr.example', clear_asr_api_key: true,
    jev_model: 'jev', jev_base_url: 'https://jev.example', jev_api_key: 'new-key', jev_observe_triage: true });
  assert.equal(element('jev-api-key').value, '');
  assert.equal(element('asr-clear-key').checked, false);
});

test('reject conflicting key changes and preserve input on save failure', async () => {
  const { settings, element } = setup();
  api.get = async () => view;
  await settings.update();
  let called = false;
  api.put = async () => { called = true; throw new Error('network'); };
  element('jev-api-key').value = 'secret';
  element('jev-clear-key').checked = true;
  await settings.save();
  assert.equal(called, false);
  assert.match(settings.status.textContent, /不能同时/);
  element('jev-clear-key').checked = false;
  await settings.save();
  assert.match(settings.status.textContent, /network/);
  assert.equal(element('jev-api-key').value, 'secret');
  settings.clearSecrets();
  assert.equal(element('jev-api-key').value, '');
});

test('old servers and read errors disable only model service settings', async () => {
  const { settings } = setup();
  api.get = async () => { throw Object.assign(new Error('not found'), { status: 404 }); };
  await settings.update();
  assert.equal(settings.fields.disabled, true);
  assert.equal(settings.refresh.disabled, false);
  assert.match(settings.status.textContent, /不支持/);
  api.get = async () => 'old server html';
  await settings.update();
  assert.equal(settings.fields.disabled, true);
  assert.match(settings.status.textContent, /不支持/);
  api.get = async () => view;
  await settings.update();
  assert.equal(settings.fields.disabled, false);
});
