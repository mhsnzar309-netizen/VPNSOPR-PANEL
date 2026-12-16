import {useState,useEffect} from 'react'
type Item={name:string,id:string,kind:string}
type Props={token:string, node:string, exit:()=>void, refresh:(name:string)=>void}
const pretty=(v:unknown)=>JSON.stringify(v,null,2)
const base={inbounds:[{listen:'127.0.0.1',port:10808,protocol:'socks',settings:{udp:true}}],outbounds:[] as object[]}
export default function Studio({token,node,exit,refresh}:Props){
 const [items,list]=useState<Item[]>([]), [error,fail]=useState(''), [name,label]=useState(''), [newKey,show]=useState('')
 const [text,edit]=useState(pretty(base)), [protocol,choose]=useState('vless'),[host,address]=useState(''),[port,setPort]=useState('443'),[secret,setSecret]=useState('')
 const [key,auth]=useState(''),[model,select]=useState('gpt-4.1-mini'),[question,ask]=useState(''),[answer,reply]=useState(''),[plan,propose]=useState(''),[busy,lock]=useState(false)
 const admin=!token.startsWith('rs_')
 async function api(path:string,body?:object,method=body?'POST':'GET'){
  const res=await fetch('/api/v1/'+path,{method,headers:{Authorization:'Bearer '+token,'Content-Type':'application/json'},body:JSON.stringify(body)})
  const data=await res.json()
  if(!res.ok)throw Error(data.detail||'خطای سرور')
  return data
 }
 async function run(fn:()=>Promise<void>){
  lock(true);fail('')
  try{await fn()}catch(e){fail(String(e))}finally{lock(false)}
 }
 async function load(){list((await api('studio')).items)}
 useEffect(()=>{void run(load)},[token])
 function append(){
  try{
   const cfg=JSON.parse(text)
   const id=secret.trim(), server={address:host.trim(),port:Number(port)}
   const v=protocol==='vmess'||protocol==='vless'
   const direct=['freedom','blackhole'].includes(protocol)
   if(!direct&&(!server.address||!Number.isInteger(server.port)||server.port<1||server.port>65535))throw Error('آدرس و پورت الزامی است')
   if(!direct&&!['socks','http'].includes(protocol)&&!id)throw Error('شناسه یا رمز لازم است')
   const settings=direct?{}:v?{vnext:[{...server,users:[protocol==='vmess'?{id,security:'auto'}:{id,encryption:'none'}]}]}:{servers:[{...server,...(protocol==='shadowsocks'?{method:'aes-256-gcm',password:id}:protocol==='trojan'?{password:id}:{})}]}
   cfg.outbounds??=[]
   cfg.outbounds.push({protocol,tag:protocol+'-'+(cfg.outbounds.length+1),settings,...(['trojan','vless'].includes(protocol)?{streamSettings:{network:'tcp',security:'tls',tlsSettings:{serverName:host.trim()}}}:{})})
   edit(pretty(cfg));fail('');setSecret('')
  }catch(e){fail(String(e))}
 }
 return <section className="content studio">
 <div className="page-heading"><h1>{admin?'ابزارهای مدیریت':'پنل نماینده'}</h1><button className="button secondary" onClick={exit}>خروج</button></div>
 {error&&<div role="alert" className="notice-bar">{error}</div>}
 {admin&&<details className="panel-card"><summary>دستیار شبکه · نود انتخاب‌شده</summary>
 <p>نود را در بخش تونل‌ها انتخاب کنید. سؤال و آمار عددی نود به ارائه‌دهنده ارسال می‌شود. رمز سرور و کلید خصوصی وارد نکنید.</p>
 <input type="password" placeholder="API Key" value={key} onChange={e=>auth(e.target.value)}/>
 <input value={model} onChange={e=>select(e.target.value)} aria-label="مدل"/>
 <textarea rows={4} placeholder="برای پیشنهاد تونل، نام، فناوری، IP محلی و مقصد و آدرس داخلی CIDR را بنویسید" value={question} onChange={e=>{ask(e.target.value);propose('')}}/>
 <button disabled={busy||!node||!key||!question} onClick={()=>run(async()=>{propose('');reply('');const r=await api('nodes/'+node+'/assistant',{api_key:key,model,question});reply(r.answer);if(r.tunnel)propose(pretty(r.tunnel))})}>تحلیل و پیشنهاد</button>
 <p>{answer}</p>
 {plan&&<><pre dir="ltr">{plan}</pre><button disabled={busy} onClick={()=>run(async()=>{if(confirm('ساخت همین اینترفیس روی نود انتخابی؟')){await api('nodes/'+node+'/tunnels',JSON.parse(plan));propose('');reply('اینترفیس ساخته شد. وضعیت لینک را در تونل‌ها ببینید.');refresh(JSON.parse(plan).name)}})}>تأیید و ساخت روی این نود</button></>}
 </details>}
 {admin&&<details className="panel-card"><summary>ایجاد نماینده</summary><p>نماینده با توکن خودش در همین آدرس وارد می‌شود و فقط به پروفایل‌های خودش دسترسی دارد.</p>
 <input placeholder="نام نماینده" value={name} onChange={e=>label(e.target.value)}/>
 <button disabled={!name||busy} onClick={()=>run(async()=>{show((await api('resellers',{name})).token);label('');await load()})}>ساخت دسترسی</button>
 {newKey&&<><p>توکن را اکنون ذخیره کنید</p><input readOnly value={newKey} onFocus={e=>e.target.select()}/><button onClick={()=>show('')}>پنهان کردن</button></>}</details>}
 <details open className="panel-card"><summary>سازندهٔ کانفیگ Xray و Outbound</summary>
 <p>اولین خروجی مسیر پیش‌فرض است. تنظیمات انتقال، TLS و مسیریابی را با سرور مقصد تطبیق دهید. فایل کامل JSON را هم می‌توانید در ویرایشگر وارد کنید.</p>
 <div className="form-grid"><select value={protocol} onChange={e=>choose(e.target.value)}>{['vless','vmess','trojan','shadowsocks','socks','http','freedom','blackhole'].map(p=><option key={p}>{p}</option>)}</select>
 <input placeholder="آدرس سرور" value={host} onChange={e=>address(e.target.value)}/>
 <input type="number" value={port} onChange={e=>setPort(e.target.value)}/>
 <input type="password" value={secret} onChange={e=>setSecret(e.target.value)} placeholder="UUID یا رمز"/></div>
 <button onClick={append}>افزودن خروجی</button>
 <textarea rows={14} dir="ltr" spellCheck={false} value={text} onChange={e=>edit(e.target.value)}/>
 <input placeholder="نام پروفایل" value={name} onChange={e=>label(e.target.value)}/>
 <button disabled={busy||!name} onClick={()=>run(async()=>{await api('profiles',{name,config:JSON.parse(text)});label('');await load()})}>ذخیره به‌عنوان پروفایل جدید</button>
 <button onClick={()=>run(async()=>{const a=document.createElement('a');a.href=URL.createObjectURL(new Blob([pretty(JSON.parse(text))],{type:'application/json'}));a.download='config.json';a.click();setTimeout(()=>URL.revokeObjectURL(a.href),1000)})}>دانلود JSON</button>
 <button onClick={()=>{edit(pretty(base));label('')}}>پروفایل خالی</button></details>
 <div className="panel-card"><h3>پروفایل‌ها و دسترسی‌ها</h3>{items.map(i=><div key={i.id}>{i.name} · {i.kind==='profile'?<button onClick={()=>run(async()=>{edit(pretty(await api('profiles/'+i.id)));label(i.name)})}>باز کردن</button>:'نماینده'}
 <button disabled={busy} onClick={()=>run(async()=>{if(confirm('حذف '+i.name+'؟')){await api('studio/'+i.id,undefined,'DELETE');await load()}})}>{i.kind==='profile'?'حذف':'لغو دسترسی'}</button></div>)}</div>
 </section>
}
