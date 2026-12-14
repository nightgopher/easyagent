import test from 'node:test';
import assert from 'node:assert/strict';
import { api } from './static/js/api.js';
import { ProviderSettings } from './static/js/provider-settings.js';

test('Magpie defaults, catalog preview and endpoint changes', async t => {
  const elements = new Map();
  globalThis.document = { getElementById(id) {
    if (!elements.has(id)) elements.set(id, {
      value:'', classList:{remove(){},add(){}}, focus(){},
      replaceChildren(...items) { this.items = items; },
    });
    return elements.get(id);
  }};
  globalThis.Option = class { constructor(label, value) { this.value = value; } };
  const original = api.post;
  t.after(() => { api.post = original; delete globalThis.Option; delete globalThis.document; });
  const form = new ProviderSettings();
  form.fill({});
  assert.equal(form.provider.value, 'magpie');
  assert.equal(form.baseURL.value, 'http://127.0.0.1:3425/v1');
  form.fill({provider:'openai',base_url:'https://direct.example',model:'old'});
  assert.equal(form.options.hidden,true);
  assert.equal(form.baseURL.value,'https://direct.example');
  form.apiKey.value='fixture';
  form.provider.value='magpie';
  form.provider.onchange();
  assert.equal(form.apiKey.value,'');
  assert.equal(form.model.value,'');
  api.post = async (path,body) => {
    assert.equal(path,'/settings/provider/models');
    assert.equal(body.api_key,'');
    return {models:[{id:'chat'},{id:'chat'}]};
  };
  await form.check.onclick();
  assert.deepEqual(form.modelList.items.map(item=>item.value),['chat']);
  api.post = async () => ({models:[{id:'stale'}]});
  form.apiKey.value='new-key';
  const pending = form.check.onclick();
  form.baseURL.oninput();
  await pending;
  assert.equal(form.apiKey.value,'');
  assert.deepEqual(form.modelList.items,[]);
});
