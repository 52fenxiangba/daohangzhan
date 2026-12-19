(() => {
  const byId = id => document.getElementById(id);
  const save = byId('save-site'), panel = byId('personal');
  const input = byId('heroSearchInput');
  const key = 'nav.personal.v1';
  const sections = {stars:'我的收藏', recent:'最近访问', terms:'站内搜索历史'};
  const validPath = /^\/html\/ls\/\d+\/\d+\.html$/;
  let state;
  function read() {
    let raw;
    try { raw = JSON.parse(localStorage.getItem(key)); } catch {}
    state = {paused:raw?.paused === true};
    for (const k in sections) {
      state[k] = Array.isArray(raw?.[k]) ? raw[k].filter(i => typeof i?.name === 'string' &&
        (k === 'terms' || validPath.test(i.path))) : [];
    }
  }
  function write() {
    try { localStorage.setItem(key, JSON.stringify(state)); }
    catch { read(); if (save || panel) alert('浏览器无法保存，请检查本地存储设置。'); }
    render();
  }
  function remember(k, entry) {
    state[k] = [entry,...state[k].filter(i => k === 'terms' ? i.name !== entry.name : i.path !== entry.path)]
      .slice(0,k === 'stars' ? 100 : 16);
  }
  function button(text, label, action) {
    const el = document.createElement('button');
    el.type='button'; el.textContent=text; el.setAttribute('aria-label',label); el.onclick=action;
    return el;
  }
  function render() {
    if (save) {
      const on=state.stars.some(i=>i.path===save.dataset.path);
      save.textContent=on?'已收藏 · 取消':'☆ 收藏网站';
      save.setAttribute('aria-pressed',String(on)); save.hidden=false;
    }
    if (!panel) return;
    panel.hidden=false;
    byId('history-switch').textContent=state.paused?'恢复记录足迹':'暂停记录足迹';
    const box=byId('personal-lists');
    box.replaceChildren();
    for(const k in sections) {
      const list=state[k];
      const title=document.createElement('h3');
      title.textContent=sections[k]+' · '+list.length;
      if(list.length && k!=='stars') title.append(button('清空','清空'+sections[k],()=>{state[k]=[];write()}));
      const row=document.createElement('div');
      row.className='personal-items';
      box.append(title,row);
      if(!list.length) row.textContent=k==='stars'?'打开网站详情页即可收藏，收藏后可拖动或用箭头排序。':'暂无记录';
      list.forEach((entry,i)=>{
        const chip=document.createElement('span'),link=document.createElement('a');
        link.href=k==='terms'?'/html/ls/0.html?q='+encodeURIComponent(entry.name):entry.path;
        link.textContent=entry.name;chip.append(link);
        if(k==='stars'){
          const move=(from,to)=>{
            if(from===to||from<0||from>=list.length)return;
            list.splice(to,0,list.splice(from,1)[0]);write();
          };
          chip.draggable=true;
          chip.ondragstart=e=>e.dataTransfer.setData('application/x-nav-index',String(i));
          chip.ondragover=e=>e.preventDefault();
          chip.ondrop=e=>{
            e.preventDefault();
            const v=e.dataTransfer.getData('application/x-nav-index');
            if(/^\d+$/.test(v))move(Number(v),i);
          };
          if(i>0)chip.append(button('←','前移'+entry.name,()=>move(i,i-1)));
          if(i<list.length-1)chip.append(button('→','后移'+entry.name,()=>move(i,i+1)));
        }
        chip.append(button('×','移除'+entry.name,()=>{list.splice(i,1);write()}));
        row.append(chip);
      });
    }
  }
  read();
  if(save){
    const entry={name:save.dataset.name,path:save.dataset.path};
    if(!state.paused){remember('recent',entry);write()}
    save.onclick=()=>{
      read();
      if(state.stars.some(i=>i.path===entry.path))state.stars=state.stars.filter(i=>i.path!==entry.path);
      else if(state.stars.length>=100)return alert('收藏已达 100 个，请先移除一个。');
      else remember('stars',entry);
      write();
    };
  }
  if(validPath.test(location.pathname)===false && /^\/html\/ls\/\d+\.html$/.test(location.pathname)&&!state.paused){
    const name=new URLSearchParams(location.search).get('q')?.trim();
    if(name&&name.length<=48){remember('terms',{name});write()}
  }
  if(panel)byId('history-switch').onclick=()=>{state.paused=!state.paused;write()};
  render();
  addEventListener('storage',event=>{if(event.key===key){read();render()}});
  addEventListener('pageshow',event=>{if(event.persisted){read();render()}});
  if(!input)return;
  const hints=document.createElement('datalist');
  hints.id='site-hints';input.after(hints);
  let timer,request;
  function suggest(){
    clearTimeout(timer);request?.abort();hints.replaceChildren();
    if(!document.querySelector('.engine-tab.active[data-key="site"]')){input.removeAttribute('list');return}
    input.setAttribute('list',hints.id);
    const q=input.value.trim();
    if(!q||q.length>48)return;
    timer=setTimeout(async()=>{
      request=new AbortController();
      try{
        const res=await fetch('/api/site-suggest?q='+encodeURIComponent(q),{signal:request.signal});
        const data=await res.json();
        if(input.value.trim()===q)hints.replaceChildren(...data.names.map(name=>new Option(name,name)));
      }catch{}
    },250);
  }
  input.addEventListener('input',suggest);
  byId('searchEngineTabs')?.addEventListener('click',suggest);
})();
