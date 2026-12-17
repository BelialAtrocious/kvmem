/* Runs before launcher.js inside WebView2. Sampling belongs to the backend. */
(() => {
  'use strict';
  if (window.top !== window || window.__kvmemManager) return;
  window.__kvmemManager = true;
  const specs = [
    {key:'temperature',label:'温度 / Temperature',flag:'--temp',aliases:['--temperature'],min:0,max:2,step:0.01},
    {key:'top_p',label:'Top P',flag:'--top-p',min:0.000001,max:1,step:'any'},
    {key:'top_k',label:'Top K',flag:'--top-k',min:0,max:2147483647,step:1},
    {key:'min_p',label:'Min P',flag:'--min-p',min:0,max:1,step:0.01},
    {key:'repetition_penalty',label:'重复惩罚 / Repeat penalty',flag:'--repeat-penalty',aliases:['--repetition-penalty'],min:0.01,max:100,step:0.01},
    {key:'presence_penalty',label:'存在惩罚 / Presence penalty',flag:'--presence-penalty',min:-2,max:2,step:0.01},
    {key:'frequency_penalty',label:'频率惩罚 / Frequency penalty',flag:'--frequency-penalty',min:-2,max:2,step:0.01},
    {key:'seed',label:'随机种子 / Seed',flag:'--seed',min:1,max:4294967295,step:1}
  ];
  const flags = new Map(specs.flatMap(s=>[s.flag,...(s.aliases||[])].map(f=>[f,s.key])));
  const supported = new Set(['temperature','top_p','top_k','seed']);
  const nativeFetch = window.fetch.bind(window);
  let token='', selection='', revision=0, timer, pending=false, saving=false;
  let values={}, effective={}, live=false, loaded=false;
  function splitArgs(args) {
    const rest=[], found={};
    for(let i=0;i<args.length;i++) {
      const text=String(args[i]), eq=text.indexOf('='), key=flags.get(eq<0?text:text.slice(0,eq));
      if(key) found[key]=eq<0?args[++i]:text.slice(eq+1); else rest.push(args[i]);
    }
    return {rest,found};
  }
  window.fetch=async (...args)=>{
    const response=await nativeFetch(...args);
    const input=args[0], url=new URL(typeof input==='string'||input instanceof URL?input:input.url,location.href);
    if(url.origin===location.origin && url.pathname==='/api/launcher/info' && response.ok)
      token=(await response.clone().json()).token||'';
    return response;
  };
  function root() {return document.querySelector('[data-launch-root]');}
  function target() {const r=root();return {backend:r?.querySelector('[data-param="Backend"]')?.value||'',model:r?.querySelector('[data-param="Model"]')?.value||''};}
  function status(text,error=false) {
    const el=document.querySelector('[data-manager-save-state]');
    if(el) {el.textContent=text;el.classList.toggle('l-error',error);}
  }
  async function api(data, post=false, path='/api/manager/sampling') {
    if(post && !token) token=(await (await nativeFetch('/api/launcher/info')).json()).token||'';
    const response=await nativeFetch(path+(post?'':'?'+new URLSearchParams(data)),post?{
      method:'POST',headers:{'Content-Type':'application/json','X-KVMem-Token':token},body:JSON.stringify(data)
    }:{});
    const result=await response.json();
    if(!response.ok) throw Error(result.error||`HTTP ${response.status}`);
    return result;
  }
  function render() {
    const section=document.querySelector('[data-manager-sampling]');
    if(!section) return;
    for(const spec of specs) {
      const input=section.querySelector(`[data-sampling="${spec.key}"]`);
      if(document.activeElement!==input) input.value=values[spec.key]??'';
      input.placeholder=!supported.has(spec.key)?'当前后端不支持此设置':effective[spec.key]===undefined?'继承后端默认值':`后端当前：${effective[spec.key]}`;
    }
  }
  async function save() {
    clearTimeout(timer);
    if(!loaded) return;
    if(saving) {pending=true;return;}
    const selected=target(), key=JSON.stringify(selected), generation=revision;
    const section=document.querySelector('[data-manager-sampling]');
    if(!section || !Array.from(section.querySelectorAll('input')).every(el=>el.reportValidity())) return;
    const numeric={};
    for(const [k,v] of Object.entries(values)) if(supported.has(k) && v!=='') numeric[k]=Number(v);
    saving=true;status('正在写入后端…');
    try {
      const result=await api({...selected,values:numeric},true);
      if(key===selection && generation===revision) {
        values=result.values;effective=result.effective;live=result.live;render();
        status(live?'已保存到后端 · 新请求立即生效':'已保存到后端 · 下次启动自动生效');
      }
    } catch(error) {if(key===selection) status('后端保存失败：'+error.message,true);}
    finally {saving=false;if(pending){pending=false;void save();}}
  }
  function changed() {
    const section=document.querySelector('[data-manager-sampling]');
    values=Object.fromEntries(Array.from(section.querySelectorAll('input'),el=>[el.dataset.sampling,el.value]));
    revision++;status('有未保存的采样设置…');clearTimeout(timer);timer=setTimeout(save,650);
  }
  let draftKey='', draftField, draftRevision=0, draftTimer;
  function autoDraft() {
    const r=root(), selected=target(), input=r?.querySelector('[data-param=DraftModel]');
    if(!input || r.hasAttribute('data-running-config')) return;
    const key=JSON.stringify(selected);
    if(draftKey===key && draftField===input) return;
    draftKey=key;draftField=input;const generation=++draftRevision;
    clearTimeout(draftTimer);
    const previous=input.value;
    // Clear the old model's draft before the original launcher's validation runs.
    input.value='';
    const update=(field,value)=>{
      const el=r.querySelector(`[data-param="${field}"]`);
      if(el && el.value!==value) {el.value=value;el.dispatchEvent(new Event('input',{bubbles:true}));el.dispatchEvent(new Event('change',{bubbles:true}));}
    };
    if(previous) input.dispatchEvent(new Event('input',{bubbles:true}));
    let note=input.parentElement.querySelector('[data-manager-draft-note]');
    if(!note) {note=document.createElement('small');note.dataset.managerDraftNote='';input.parentElement.append(note);}
    note.textContent=selected.model?'正在检查同目录的 dSpark / DFlash…':'选择模型后自动匹配 dSpark / DFlash';
    draftTimer=setTimeout(async ()=>{
      try {
        const result=await api({model:selected.model,current:previous},true,'/api/manager/draft');
        if(generation!==draftRevision || !input.isConnected || JSON.stringify(target())!==key || r.hasAttribute('data-running-config')) return;
        const mode=r.querySelector('[data-param=SpeculativeMode]');
        const supportedMode=result.mode && Array.from(mode?.options||[]).some(o=>o.value===result.mode && !o.disabled);
        if(result.path) {
          input.value=result.path;
          if(supportedMode) {
            update('SpeculativeMode',result.mode);
            const count=r.querySelector('[data-param=DraftTokens]');
            if(!count || Number(count.value)<=0) update('DraftTokens',result.mode==='dflash2'?'5':'2');
            update('DraftPolicy',selected.backend==='polystrata'?'adaptive':'fixed');
          }
          note.textContent='已自动匹配：'+result.path.split(/[\\/]/).pop()+(supportedMode?'':'（当前引擎不支持此草稿方式）');
        } else {
          input.value='';
          // Qwen MTP is embedded; other external-draft modes need a file.
          if(mode?.value==='dflash2' || (mode?.value==='mtp' && !result.family?.startsWith('qwen'))) {
            update('SpeculativeMode','none');update('DraftTokens','0');update('DraftPolicy','fixed');
          }
          note.textContent='同目录未找到匹配的 dSpark / DFlash，已清空草稿路径';
        }
        input.dispatchEvent(new Event('input',{bubbles:true}));
        input.dispatchEvent(new Event('change',{bubbles:true}));
      } catch(error) {
        if(generation===draftRevision) note.textContent='草稿路径已清空；自动检测失败：'+error.message;
      }
    },300);
  }
  async function load(selected,key,legacy) {
    try {
      const result=await api(selected);
      if(key!==selection) return;
      values=result.values;effective=result.effective;live=result.live;loaded=true;
      if(!Object.keys(values).length && Object.keys(legacy).length) {
        values=Object.fromEntries(Object.entries(legacy).filter(([k,v])=>supported.has(k)&&v!==''));
        status('已读取旧采样设置 · 请保存到后端');
      } else status(live?'当前为后端默认值 · 修改后新请求立即生效':'采样设置保存在后端，启动时自动恢复');
      render();install();
    } catch(error) {if(key===selection) status('读取后端采样失败：'+error.message,true);}
  }
  function install() {
    const r=root(), anchor=r?.querySelector('.l-tabs')?.closest('section');
    if(!anchor) return;
    autoDraft();
    let section=r.querySelector('[data-manager-sampling]');
    if(!section) {
      section=document.createElement('section');section.className='s-card';section.dataset.managerSampling='';
      section.innerHTML='<h2>温度与采样</h2><p class="l-muted">按模型保存在后端，模型重启后自动恢复。运行中修改对新请求立即生效；留空继承引擎默认值。</p><div class="l-fields"></div><div class="l-row"></div>';
      for(const spec of specs) {
        const label=document.createElement('label');label.className='l-field';
        const span=document.createElement('span');span.textContent=spec.label;
        const input=document.createElement('input');input.type='number';input.dataset.sampling=spec.key;input.setAttribute('aria-label',spec.label);
        for(const key of ['min','max','step']) input.setAttribute(key,spec[key]);
        input.addEventListener('input',changed);label.append(span,input);section.querySelector('.l-fields').append(label);
      }
      const button=document.createElement('button');button.type='button';button.className='s-button';button.textContent='保存采样';button.onclick=()=>void save();
      const reset=button.cloneNode(true);reset.textContent='恢复后端默认值';reset.onclick=()=>{values={};revision++;render();void save();};
      const state=document.createElement('span');state.dataset.managerSaveState='';state.setAttribute('role','status');state.setAttribute('aria-live','polite');
      section.querySelector('.l-row').append(button,reset,state);anchor.after(section);
    }
    const selected=target(), key=JSON.stringify(selected);
    // Remove unsupported sampling CLI options left by the old manager.
    const raw=r.querySelector('[data-native]');let legacy={};
    try {
      const args=JSON.parse(raw?.value||'[]'), parsed=splitArgs(args);legacy=parsed.found;
      if(raw && parsed.rest.length!==args.length) {
        raw.value=JSON.stringify(parsed.rest);
        queueMicrotask(()=>raw.isConnected&&raw.dispatchEvent(new Event('input',{bubbles:true})));
      }
    } catch { /* The launcher's own validation reports invalid native JSON. */ }
    if(key!==selection) {
      selection=key;loaded=false;values={};effective={};clearTimeout(timer);render();
      if(selected.backend==='polystrata' && selected.model) {
        if(!Object.keys(legacy).length) {
          try {legacy=JSON.parse(localStorage.getItem('kvmem-manager-sampling-v1')||'{}')[selected.backend]||{};} catch {}
        }
        status('正在读取后端采样设置…');void load(selected,key,legacy);
      } else status(selected.model?'当前引擎尚未支持持久采样设置':'请先选择模型');
    }
    for(const el of section.querySelectorAll('input,button')) el.disabled=!loaded || (el.dataset.sampling && !supported.has(el.dataset.sampling));
    render();
  }
  function ready() {
    const style=document.createElement('style');style.textContent=`
      .s-nav [data-page="chat"],[data-chat-link],[data-view="chat"]{display:none!important}
      [data-manager-sampling]{padding:20px;margin-top:16px}
      [data-manager-sampling] h2{font-size:18px;margin:0 0 8px}
      [data-manager-sampling] .l-row{display:flex;align-items:center;flex-wrap:wrap;gap:12px;margin-top:16px}
      [data-manager-sampling] input{width:100%;box-sizing:border-box}
    `;document.head.append(style);
    const appearance=document.querySelector('[data-theme-select]');
    if(appearance && appearance.value!=='system') {appearance.value='system';appearance.dispatchEvent(new Event('change',{bubbles:true}));}
    document.querySelectorAll('[data-page="chat"],[data-chat-link]').forEach(el=>{el.hidden=true;el.setAttribute('aria-hidden','true');el.tabIndex=-1;});
    const guard=()=>{if(document.querySelector('#app')?.dataset.currentPage==='chat')document.querySelector('[data-page="config"]')?.click();};
    window.addEventListener('kvmem-page-change',guard);
    let queued=false;
    new MutationObserver(()=>{if(!queued){queued=true;requestAnimationFrame(()=>{queued=false;install();guard();});}})
      .observe(root()||document.body,{childList:true,subtree:true,attributes:true,attributeFilter:['data-running-config']});
    // Capture model changes before the launcher's health checks see an old DraftModel.
    document.addEventListener('input',event=>{if(event.target.matches('[data-param=Model],[data-param=Backend]'))autoDraft();},true);
    document.addEventListener('change',event=>{if(event.target.matches('[data-param]'))install();});
    install();guard();
  }
  if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',ready,{once:true});else ready();
})();
