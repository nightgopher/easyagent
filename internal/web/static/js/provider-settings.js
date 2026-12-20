import { api } from './api.js';

export class ModelServicesSettings {
  constructor() {
    const element = id => document.getElementById(id);
    this.fields = element('model-services-fields');
    this.refresh = element('model-services-refresh');
    this.status = element('model-services-status');
    this.observe = element('jev-observe-triage');
    this.services = Object.fromEntries(['asr', 'jev'].map(name => [name, {
      model: element(`${name}-model`), url: element(`${name}-base-url`),
      key: element(`${name}-api-key`), clear: element(`${name}-clear-key`),
    }]));
    this.loaded = false;
    this.pending = false;
    element('model-services-form').onsubmit = event => { event.preventDefault(); void this.save(); };
    this.refresh.onclick = () => this.update();
  }
  fill(data) {
    if (!data || typeof data !== 'object' || typeof data.jev_observe_triage !== 'boolean' ||
        !['asr', 'jev'].every(name => typeof data[`${name}_api_key_set`] === 'boolean')) {
      throw new Error('服务器返回了不支持的模型服务设置');
    }
    for (const [name, service] of Object.entries(this.services)) {
      service.model.value = data[`${name}_model`] || '';
      service.url.value = data[`${name}_base_url`] || '';
      service.key.value = '';
      service.key.placeholder = data[`${name}_api_key_set`] ? '已保存；留空保留现有密钥' : '未设置密钥';
      service.clear.checked = false;
    }
    this.observe.checked = data.jev_observe_triage;
    this.loaded = true;
  }
  busy(value) {
    this.pending = value;
    this.fields.disabled = value || !this.loaded;
    this.refresh.disabled = value;
  }
  message(text, error = false) {
    this.status.textContent = text;
    this.status.classList.toggle('is-error', error);
  }
  async update() {
    if (this.pending) return;
    this.loaded = false;
    this.busy(true);
    this.message('正在读取…');
    try {
      this.fill(await api.get('/settings/model-services'));
      this.message('');
    } catch (error) {
      this.message([404, 405, 501].includes(error.status) ? '当前服务版本不支持模型服务设置，请升级服务。' : `读取失败：${error.message}`, true);
    } finally { this.busy(false); }
  }
  async save() {
    if (this.pending || !this.loaded) return;
    const payload = { jev_observe_triage: this.observe.checked };
    for (const [name, service] of Object.entries(this.services)) {
      if (service.clear.checked && service.key.value) {
        this.message('不能同时输入新密钥并勾选清除密钥。', true);
        return;
      }
      payload[`${name}_model`] = service.model.value.trim();
      payload[`${name}_base_url`] = service.url.value.trim();
      if (service.key.value) payload[`${name}_api_key`] = service.key.value;
      if (service.clear.checked) payload[`clear_${name}_api_key`] = true;
    }
    this.busy(true);
    this.message('正在保存…');
    try {
      this.fill(await api.put('/settings/model-services', payload));
      this.message('模型服务设置已保存。');
    } catch (error) {
      this.message(`保存失败：${error.message}`, true);
    } finally { this.busy(false); }
  }
  clearSecrets() {
    for (const service of Object.values(this.services)) service.key.value = '';
  }
}

// 「模型连接」设置卡片：读取/更新 provider、接口地址、API 密钥与默认模型。
export class ProviderSettings {
  constructor() {
    this.provider = document.getElementById('provider-select');
    this.baseURL = document.getElementById('provider-base-url');
    this.apiKey = document.getElementById('provider-api-key');
    this.model = document.getElementById('provider-model');
    this.modelList = document.getElementById('provider-model-list');
    this.saveButton = document.getElementById('provider-save');
    this.refresh = document.getElementById('provider-refresh');
    this.status = document.getElementById('provider-status');
    this.pending = false;
    document.getElementById('provider-form').onsubmit = event => { event.preventDefault(); this.save(); };
    this.refresh.onclick = () => this.update();
    this.options = document.getElementById('magpie-options');
    this.check = document.getElementById('magpie-check');
    this.generation = 0;
    this.check.onclick = () => this.loadModelOptions(true);
    this.provider.onchange = () => {
      this.options.hidden = this.provider.value !== 'magpie';
      this.apiKey.value = '';
      this.apiKey.placeholder = '输入此服务的 API 密钥';
      this.baseURL.value = this.options.hidden ? '' : 'http://127.0.0.1:3425/v1';
      this.model.value = '';
      this.invalidate();
    };
    this.baseURL.oninput = () => {
      this.apiKey.value = '';
      this.apiKey.placeholder = '请输入新地址对应的密钥';
      this.invalidate();
    };
    this.apiKey.oninput = () => this.invalidate();
  }
  invalidate() {
    this.generation++;
    this.modelList.replaceChildren();
    this.status.textContent = '';
    this.status.classList.remove('is-error');
  }
  fill(data) {
    this.invalidate();
    const provider = data.provider || 'magpie';
    this.provider.value = provider;
    if (!this.provider.value) {
      this.provider.add(new Option(provider + '（账号管理）',provider));
      this.provider.value = provider;
    }
    this.options.hidden = provider !== 'magpie';
    this.baseURL.value = data.provider ? data.base_url || '' : 'http://127.0.0.1:3425/v1';
    this.model.value = data.provider ? data.model || '' : '';
    this.apiKey.value = '';
    this.apiKey.placeholder = data.provider && data.api_key_set ? '已保存，留空保留现有密钥' : '输入 API 密钥';
  }
  async update() {
    if (this.pending) return;
    this.pending = true;
    this.saveButton.disabled = this.refresh.disabled = true;
    this.invalidate();
    this.status.textContent = '正在读取…';
    this.status.classList.remove('is-error');
    try {
      this.fill(await api.get('/settings/provider'));
      this.status.textContent = '';
      void this.loadModelOptions();
    } catch (error) {
      this.status.textContent = `读取失败：${error.message}`;
      this.status.classList.add('is-error');
    } finally {
      this.pending = false;
      this.refresh.disabled = false;
      this.saveButton.disabled = false;
    }
  }
  async loadModelOptions(test = false) {
    const generation = ++this.generation;
    if (test) {
      this.status.textContent = '正在读取网关模型…';
      this.status.classList.remove('is-error');
      this.check.disabled = true;
    }
    try {
      const data = test ? await api.post('/settings/provider/models', {
        base_url: this.baseURL.value.trim(), api_key: this.apiKey.value.trim(),
      }) : await api.get('/models');
      if (generation !== this.generation) return;
      const catalog = new Map((data.models || []).filter(m => m.id).map(m => [m.id, m]));
      const ids = [...catalog.keys()];
      this.modelList.replaceChildren(...ids.map(id => {
        const item = catalog.get(id);
        return new Option(item.supports_images ? id + '（支持图像）' : id, id);
      }));
      if (test) {
        if (!ids.length) throw Error('网关未返回可用模型，请检查授权范围。');
        this.status.textContent = '已连接，获取到 ' + ids.length + ' 个模型。请在模型栏选择对话模型。';
        this.model.focus();
      }
    } catch (error) {
      if (test && generation === this.generation) {
        this.status.textContent = '测试失败 · ' + error.message;
        this.status.classList.add('is-error');
      }
    } finally {
      if (test) this.check.disabled = false;
    }
  }
  async save() {
    if (this.pending) return;
    this.pending = true;
    this.invalidate();
    this.saveButton.disabled = this.refresh.disabled = this.check.disabled = true;
    this.status.textContent = '正在保存…';
    this.status.classList.remove('is-error');
    try {
      this.fill(await api.put('/settings/provider', {
        provider: this.provider.value,
        base_url: this.baseURL.value.trim(),
        api_key: this.apiKey.value.trim(),
        model: this.model.value.trim(),
      }));
      void this.loadModelOptions();
      this.status.textContent = '已保存。新会话将使用新连接；进行中的会话仍使用原连接。';
    } catch (error) {
      this.status.textContent = `保存失败：${error.message}`;
      this.status.classList.add('is-error');
    } finally {
      this.pending = false;
      this.saveButton.disabled = this.refresh.disabled = this.check.disabled = false;
      this.apiKey.value = '';
    }
  }
}
