import { api } from './api.js';
import { el, row } from './settings-elements.js';

function field(form,label,value='',tag='input') {
  const wrap=el('label',label);
  const input=el(tag,null,'settings-input');
  input.value=value;
  wrap.append(input);
  form.append(wrap);
  return input;
}
function check(form,label,checked) {
  const wrap=el('label',label,'pref-check');
  const input=el('input');
  input.type='checkbox';
  input.checked=!!checked;
  wrap.prepend(input);
  form.append(wrap);
  return input;
}
function editor(box,kind,record,agents,defaults,refresh) {
  const team=kind==='teams';
  const form=el('form',null,'pref-editor');
  const name=field(form,'名称',record.name);
  name.required=true;
  name.maxLength=100;
  const text=field(form,team?'说明':'角色指令',team?record.description:record.instructions,'textarea');
  text.required=!team;
  let collect;
  if (team) {
    const leader=field(form,'负责人','','select');
    const members=[];
    for (const a of agents.filter(a=>!a.disabled || record.leader_id===a.id || record.members?.some(m=>m.agent_id===a.id))) {
      leader.add(new Option(a.name,a.id,false,record.leader_id===a.id));
      const member=record.members?.find(m=>m.agent_id===a.id);
      members.push({input:check(form,a.name,member),data:member||{agent_id:a.id}});
    }
    leader.onchange=()=>{
      for (const m of members) m.input.disabled=m.data.agent_id===leader.value;
    };
    leader.onchange();
    collect=()=>{
      const selected=members.filter(m=>m.input.checked&&!m.input.disabled).map(m=>m.data);
      if (!selected.length||selected.length>8) throw Error('请在负责人以外选择 1 至 8 名成员。');
      return {description:text.value,leader_id:leader.value,members:selected};
    };
  } else {
    const model=field(form,'模型 ID（留空跟随主机）',record.model);
    const memory=check(form,'启用独立记忆',record.memory_enabled);
    const tools=field(form,'允许的工具（逗号分隔）',(record.tools??defaults).join(', '));
    const skills=field(form,'技能名称（逗号分隔）',(record.skills||[]).join(', '));
    const split=input=>input.value.split(/[,，]/).map(s=>s.trim()).filter(Boolean);
    collect=()=>({instructions:text.value,model:model.value.trim(),memory_enabled:memory.checked,tools:split(tools),skills:split(skills)});
  }
  const enabled=check(form,'启用',!record.disabled);
  const save=el('button','保存','btn btn-primary');
  const cancel=el('button','取消','btn btn-ghost');
  cancel.type='button';
  cancel.onclick=refresh;
  const status=el('p','','settings-notice');
  status.role='status';
  form.append(save,cancel,status);
  form.onsubmit=async event=>{
    event.preventDefault();
    if (save.disabled) return;
    save.disabled=cancel.disabled=true;
    try {
      const payload={...record,name:name.value.trim(),disabled:!enabled.checked,...collect()};
      if (record.id) await api.put('/'+kind+'/'+encodeURIComponent(record.id),payload);
      else await api.post('/'+kind,payload);
      await refresh();
    } catch(e) {
      status.textContent='保存失败 · '+e.message;
      save.disabled=cancel.disabled=false;
    }
  };
  box.replaceChildren(form);
  name.focus();
}

async function knowledge(box,agents) {
  const {sources}=await api.get('/knowledge/sources');
  box.append(el('h3','知识来源'));
  for (const s of sources||[]) box.append(row(s.name,s.problem||s.path,el('span',s.disabled?'停用':s.available?'可用':'不可用','pref-tag')));
  if (!sources?.length) box.append(el('p','尚未接入知识来源。','settings-hint'));
  if (!agents.length) return;
  const select=field(box,'查看 Agent 的记忆','','select');
  for (const a of agents) select.add(new Option(a.name,a.id));
  const list=el('div');
  box.append(list);
  select.onchange=async()=>{
    const id=select.value;
    const items=el('div');
    list.replaceChildren(items);
    const more=el('button','加载更多','btn');
    let offset=0;
    more.onclick=async()=>{
      more.disabled=true;
      more.textContent='正在读取…';
      try {
        const data=await api.get('/agents/'+encodeURIComponent(id)+'/memories?offset='+offset);
        for (const m of data.memories||[]) items.append(row(m.key,m.content));
        offset+=data.memories?.length||0;
        if (!offset) items.append(el('p',data.enabled?'尚无记忆。':'此 Agent 未开启记忆。','settings-hint'));
        more.hidden=!data.has_more;
        more.textContent='加载更多';
      } catch(e) { more.textContent='读取失败，点击重试'; }
      finally {more.disabled=false;}
    };
    list.append(more);
    await more.onclick();
  };
  await select.onchange();
}

export async function renderWorkspace(kind,box) {
  const {agents=[],default_tools=[]}=await api.get('/agents');
  if (kind==='knowledge') return knowledge(box,agents||[]);
  const team=kind==='teams';
  const records=(team?(await api.get('/teams')).teams:agents)||[];
  const add=el('button',team?'新建专家团':'新建 Agent','btn btn-primary');
  const ready=!team||(agents||[]).filter(a=>!a.disabled).length>=2;
  add.disabled=!ready;
  const refresh=async()=>{
    box.replaceChildren(el('p','正在刷新…'));
    try { await renderWorkspace(kind,box); }
    catch(e) { box.replaceChildren(el('p','刷新失败 · '+e.message)); }
  };
  const edit=record=>editor(box,kind,record,agents||[],default_tools,refresh);
  add.onclick=()=>edit({});
  box.replaceChildren(row(team?'协作分工':'角色与能力',team?'选择一名负责人和 1 至 8 名成员。':'为每个角色配置模型、工具和技能。',add));
  if (!ready) box.append(el('p','请先启用至少两名业务 Agent，再组建专家团。','settings-hint'));
  for (const record of records) {
    const button=el('button','编辑','btn');
    button.onclick=()=>edit(record);
    const detail=team?(record.members?.length||0)+' 名成员':(record.model||'跟随主机')+' · '+(record.tools?.length||0)+' 个工具';
    box.append(row(record.name,(record.disabled?'已停用 · ':'')+detail,button));
  }
}
