(()=>{
const tabs=document.querySelector('#opsTabs')
if(!tabs)return
const buttons=[...tabs.querySelectorAll('button')]
const show=key=>{
 document.querySelectorAll('[data-page]').forEach(el=>el.hidden=el.dataset.page!==key)
 buttons.forEach(b=>b.classList.toggle('active',b.dataset.view===key))
}
buttons.forEach(b=>{b.className='adm-slot-tab';b.onclick=()=>{show(b.dataset.view);history.replaceState(null,'','?view='+b.dataset.view)}})
const view=new URLSearchParams(location.search).get('view')
show(buttons.some(b=>b.dataset.view===view)?view:'layout')
document.querySelector('#opFile').onchange=async e=>{if(e.target.files.length)document.querySelector('#opLines').value=await e.target.files[0].text()}
document.querySelectorAll('#blocks,.op-cards').forEach(list=>{
 let from,busy=false
 const item=e=>e.target.closest('tr,button')
 list.ondragstart=e=>{if(busy||!item(e))return e.preventDefault();from=item(e);e.dataTransfer.setData('text/plain','move')}
 list.ondragend=()=>from=null
 list.ondragover=e=>{if(from)e.preventDefault()}
 list.ondrop=async e=>{
 e.preventDefault()
 const to=item(e)
 if(!from||!to||from===to||from.dataset.group!==to.dataset.group)return
 const before=[...list.children]
 list.insertBefore(from,before.indexOf(from)<before.indexOf(to)?to.nextSibling:to)
 if(!list.dataset.slot)return
 busy=true
 const status=document.querySelector('#opStatus')
 try{
 const body=new URLSearchParams({ids:[...list.children].map(el=>el.dataset.id).join(','),slot:list.dataset.slot,csrf_token:document.querySelector('[name=csrf_token]').value})
 const res=await fetch(document.body.dataset.adminBase+'/api/home-slots/reorder',{method:'POST',body})
 if(!(await res.json()).ok)throw Error()
 status.textContent='排序已保存'
 document.querySelector('#opFrame').src='/'
 }catch{list.append(...before);status.textContent='保存失败，请刷新重试'}
 finally{busy=false}
 }
})
})()
