import { el, row } from './settings-elements.js';
import { api } from './api.js';
import { renderWorkspace } from './settings-workspace.js';

const groups = [
  ['个人偏好', [
    ['general','常规','M3 5h18v12H3z M9 21h6 M12 17v4'],
    ['appearance','外观','M12 3a9 9 0 1 0 9 9 9 9 0 0 1-9-9Z'],
    ['usage','用量统计','M4 20V10 M12 20V4 M20 20v-7']]],
  ['连接与能力', [
    ['models','模型连接','M12 2 3 7v10l9 5 9-5V7z M3 7l9 5 9-5 M12 12v10','新会话生效'],
    ['services','语音与 Jev','M9 5a3 3 0 0 1 6 0v6a3 3 0 0 1-6 0z M5 10a7 7 0 0 0 14 0 M12 17v5'],
    ['permissions','工具权限','M12 2 4 5v6q0 7 8 11 8-4 8-11V5z M9 12l2 2 4-5'],
    ['skills','技能','M12 2q1 9 10 10-9 1-10 10-1-9-10-10Q11 11 12 2Z','新会话生效'],
    ['mcp','MCP 工具','M10 7V3 M14 7V3 M6 7h12v4a6 6 0 0 1-12 0z M12 17v5'],
    ['feishu','飞书机器人','M2 10 22 3l-7 19-4-8z M11 14 22 3']]],
  ['智能体', [
    ['agents','业务 Agent','M8 7a4 4 0 1 0 8 0 4 4 0 1 0-8 0 M4 21a8 7 0 0 1 16 0'],
    ['teams','专家团','M3 20a6 6 0 0 1 12 0 M6 8a3 3 0 1 0 6 0 3 3 0 1 0-6 0 M16 5q6 3 0 6 M17 14q4 1 4 6'],
    ['knowledge','记忆与知识','M12 6Q7 3 2 5v14q5-2 10 1 5-3 10-1V5q-5-2-10 1v14']]]
];

const themes = {dark:'青夜', light:'浅色', system:'跟随系统'};
function applyTheme(value) {
  document.documentElement.dataset.theme = value === 'system'
    ? (matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark') : value;
}
function appearance(box) {
  const choices = el('div',null,'theme-choices');
  box.append(el('p','仅保存在当前浏览器，选择后立即生效。','settings-hint'),choices);
  for (const [id,label] of Object.entries(themes)) {
    const button = el('button',label,'theme-'+id);
    button.setAttribute('aria-pressed', (localStorage.getItem('ea.theme') || 'dark') === id);
    button.onclick = () => {
      localStorage.setItem('ea.theme',id);
      applyTheme(id);
      for (const option of choices.children) option.setAttribute('aria-pressed', option === button);
    };
    choices.append(button);
  }
}

async function usage(box,state,days=30) {
  const period = el('select',null,'settings-input');
  period.setAttribute('aria-label','统计周期');
  for (const n of [7,30,90]) period.add(new Option('近 '+n+' 天',n,false,n===days));
  period.onchange = () => {
    const next = el('section');
    box.replaceWith(next);
    load(next,()=>usage(next,state,Number(period.value)));
  };
  const since = new Date(Date.now()-days*86400000).toISOString();
  const {total,sessions} = await api.get('/usage/summary?since='+encodeURIComponent(since));
  const stats = el('div',null,'usage-grid');
  const fmt = n => Number(n||0).toLocaleString('zh-CN');
  for (const [label,value] of [['输入 Token',total.input_tokens],['输出 Token',total.output_tokens],['执行次数',total.run_count]]) {
    const metric = el('div');
    metric.append(el('span',label),el('strong',fmt(value)));
    stats.append(metric);
  }
  box.append(row('主机用量','按已记录的任务统计',period), stats, el('h3','会话用量排行'));
  const tokens = s => (s.input_tokens||0)+(s.output_tokens||0);
  const ranked = (sessions||[]).sort((a,b)=>tokens(b)-tokens(a));
  if (!ranked.length) box.append(el('p','这段时间没有用量记录。','settings-hint'));
  for (const s of ranked) {
    const name = state.sessions.find(item=>item.id===s.session_id)?.title || s.session_id;
    const bar = el('progress');
    bar.max = tokens(ranked[0]) || 1;
    bar.value = tokens(s);
    bar.setAttribute('aria-label',name);
    box.append(row(name,fmt(tokens(s))+' Token · '+fmt(s.run_count)+' 次执行',bar));
  }
}

async function skills(box) {
  const data = await api.get('/skills/local');
  const search = el('input',null,'settings-input');
  search.type='search';
  search.placeholder='搜索技能名称或说明';
  search.setAttribute('aria-label','搜索技能');
  const count = el('p',null,'settings-hint');
  const list = el('div');
  box.append(search,count,list);
  function draw() {
    const items = (data.skills||[]).filter(s=>(s.name+' '+s.description).toLowerCase().includes(search.value.trim().toLowerCase()));
    count.textContent = '共 '+items.length+' 项 · 已启用 '+items.filter(s=>s.enabled).length+' 项';
    list.replaceChildren();
    for (const s of items) {
      const toggle = el('button',s.enabled?'已启用':'已停用','btn');
      toggle.setAttribute('role','switch');
      toggle.setAttribute('aria-label',s.name);
      toggle.setAttribute('aria-checked',s.enabled);
      toggle.onclick = async () => {
        toggle.disabled=true;
        try {
          const updated = await api.put('/skills/local',{path:s.path,enabled:!s.enabled});
          const current = updated.skills.find(skill=>skill.path===s.path);
          if (!current) throw Error('请刷新技能列表');
          Object.assign(s,current);
          draw();
          [...list.querySelectorAll('button')][items.indexOf(s)]?.focus({preventScroll:true});
        } catch (e) { toggle.disabled=false; count.textContent='保存失败 · '+e.message; }
      };
      list.append(row(s.name,s.description||s.origin,toggle));
    }
  }
  search.oninput=draw;
  draw();
  for (const problem of data.problems||[]) box.append(el('p',problem.message,'settings-hint'));
}

async function load(box,render) {
  const message=el('p','正在加载…','settings-notice');
  message.role='status';
  box.append(message);
  try { await render(); message.remove(); }
  catch(e) { message.textContent='加载失败 · '+e.message; message.classList.add('is-error'); }
}

export function setupSettings(state,mcp) {
  const link=el('link');
  link.rel='stylesheet';
  link.href='/css/settings-center.css';
  document.head.append(link);
  const theme = () => applyTheme(localStorage.getItem('ea.theme')||'dark');
  theme();
  matchMedia('(prefers-color-scheme: light)').addEventListener('change',theme);
  const root=document.getElementById('page-settings');
  const layout=root.querySelector('.settings-layout');
  const rail=el('nav',null,'pref-rail');
  const mobile=el('select',null,'settings-input pref-mobile');
  rail.setAttribute('aria-label','设置分类');
  mobile.setAttribute('aria-label','选择设置分类');
  const scroll=el('div',null,'pref-scroll');
  const heading=el('header',null,'pref-heading');
  const custom=el('div');
  layout.querySelector('.settings-heading').remove();
  layout.querySelector('.settings-tabs').hidden=true;
  const actions=el('div',null,'pref-actions');
  const save=document.getElementById('provider-save');
  save.before(actions);
  actions.append(save,document.getElementById('provider-refresh'));
  save.textContent='保存连接';
  layout.prepend(heading);
  layout.append(custom);
  scroll.append(layout);
  root.append(rail,scroll);
  rail.append(mobile);
  const sections = {
    models:['provider-form'], services:['model-services-form'],
    permissions:['tool-discovery-form','permission-defaults-form','builtin-tools'],
    feishu:['settings-feishu'], mcp:['settings-mcp']
  };
  const entries=new Map();
  for (const [group,pages] of groups) {
    rail.append(el('h3',group));
    for (const [id,label,path,effect] of pages) {
      if (id==='services' && !document.getElementById('model-services-form')) continue;
      const button=el('button',label);
      const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
      svg.setAttribute('viewBox','0 0 24 24');
      svg.setAttribute('aria-hidden','true');
      const icon=document.createElementNS(svg.namespaceURI,'path');
      icon.setAttribute('d',path);
      svg.append(icon);
      button.prepend(svg);
      button.onclick=()=>select(id);
      entries.set(id,{label,effect,button});
      rail.append(button);
      mobile.add(new Option(label,id));
    }
  }
  const query=new URLSearchParams(location.search);
  let current = query.get('mcp')==='1' || query.has('code') ? 'mcp' : query.get('section');
  if (!entries.has(current)) current='models';
  mobile.onchange=()=>select(mobile.value);
  function select(id) {
    current=id;
    mobile.value=id;
    const {label,effect}=entries.get(id);
    for (const [key,item] of entries) item.button.setAttribute('aria-current',key===id?'page':'false');
    heading.replaceChildren(el('h1',label));
    if (effect) heading.append(el('span',effect,'pref-tag'));
    if (mcp.selectedTab!==id) mcp.selectTab(id==='mcp'?'mcp':'feishu');
    for (const [key,ids] of Object.entries(sections)) for (const name of ids) {
      const section=document.getElementById(name);
      if (section) section.hidden=key!==id;
    }
    scroll.scrollTop=0;
    const box=el('section');
    custom.replaceChildren(box);
    if (id==='general') {
      box.append(row('运行主机',location.host,el('span',location.protocol==='https:'?'HTTPS':'HTTP','pref-tag')),
        row('核心版本',document.getElementById('build-version').textContent),
        row('发送消息','Enter 发送，Shift + Enter 换行。输入 / 打开命令菜单。'));
      api.get('/health').then(data=>box.children[1].querySelector('p').textContent=data.version||'dev').catch(()=>{});
    } else if (id==='appearance') appearance(box);
    else if (id==='usage') load(box,()=>usage(box,state));
    else if (id==='skills') load(box,()=>skills(box));
    else if (!sections[id]) load(box,()=>renderWorkspace(id,box));
  }
  return () => select(current);
}
