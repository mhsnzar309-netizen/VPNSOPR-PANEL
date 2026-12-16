import Studio from './Studio'
import { FormEvent, useCallback, useEffect, useMemo, useState } from 'react'

type NodeRecord = {
  id: string
  name: string
  agent_url: string
  enabled: boolean
  created_at: string
}

type TunnelRecord = {
  name: string
  type: string
  mtu: number
  state?: string
  flags?: string[]
  rx_bytes?: number
  tx_bytes?: number
}

type NodeMetrics = {
  hostname: string
  os_release: string
  architecture: string
  cpu_cores: number
  load_1m: number
  load_5m: number
  load_15m: number
  memory_total_bytes: number
  memory_available_bytes: number
  disk_total_bytes: number
  disk_available_bytes: number
  uptime_seconds: number
  tunnel_count: number
  tunnel_rx_bytes: number
  tunnel_tx_bytes: number
}

type RouteRecord = {
  destination: string
  gateway?: string
  device: string
  table: number
  metric: number
}

type Page = 'studio' | 'overview' | 'nodes' | 'tunnels' | 'routing'

const tunnelLabels: Record<string, string> = {
  wireguard: 'WireGuard', gre: 'GRE', ipip: 'IPIP', sit: 'SIT',
  vxlan: 'VXLAN', gretap: 'GRETAP', xfrm: 'XFRM',
}

async function request<T>(token: string, path: string, init: RequestInit = {}): Promise<T> {
  const response = await fetch(path, {
    ...init,
    headers: {
      Authorization: `Bearer ${token}`,
      ...(init.body ? { 'Content-Type': 'application/json' } : {}),
      ...init.headers,
    },
  })
  if (!response.ok) {
    const error = await response.json().catch(() => ({ detail: 'پاسخ نامعتبر از سرور' }))
    throw new Error(error.detail || `خطای ${response.status}`)
  }
  if (response.status === 204) return undefined as T
  return response.json() as Promise<T>
}

function bytes(value = 0): string {
  if (!Number.isFinite(value) || value < 0) return '—'
  if (value < 1000) return `${value} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let size = value / 1000
  let unit = 0
  while (size >= 1000 && unit < units.length - 1) { size /= 1000; unit += 1 }
  return `${size.toFixed(size < 10 ? 1 : 0)} ${units[unit]}`
}

function Icon({ name }: { name: string }) {
  const common = { width: 19, height: 19, viewBox: '0 0 24 24', fill: 'none', stroke: 'currentColor', strokeWidth: 1.7, strokeLinecap: 'round' as const, strokeLinejoin: 'round' as const }
  const paths: Record<string, React.ReactNode> = {
    overview: <><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></>,
    nodes: <><rect x="4" y="4" width="16" height="6" rx="2"/><rect x="4" y="14" width="16" height="6" rx="2"/><path d="M8 7h.01M8 17h.01M12 7h5M12 17h5"/></>,
    tunnels: <><circle cx="6" cy="12" r="3"/><circle cx="18" cy="12" r="3"/><path d="M9 12h6M12 9v6"/></>,
    search: <><circle cx="10.8" cy="10.8" r="6.3"/><path d="m16 16 4.3 4.3"/></>,
    refresh: <><path d="M20 7v5h-5M4 17v-5h5"/><path d="M5.7 9A7 7 0 0 1 18 6.5L20 12M4 12l2 5.5A7 7 0 0 0 18.3 15"/></>,
    plus: <><path d="M12 5v14M5 12h14"/></>,
    chevron: <path d="m9 18 6-6-6-6"/>,
    theme: <><path d="M20.5 14.5A8.5 8.5 0 0 1 9.5 3.6a8.5 8.5 0 1 0 11 10.9Z"/><path d="M16 4v4M14 6h4"/></>,
    logout: <><path d="M10 17l5-5-5-5M15 12H3"/><path d="M12 3h6a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-6"/></>,
    copy: <><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v9a2 2 0 0 0 2 2h3"/></>,
    trash: <><path d="M4 7h16M10 11v6M14 11v6M6 7l1 14h10l1-14M9 7V4h6v3"/></>,
    arrow: <><path d="M7 17 17 7M7 7h10v10"/></>,
  }
  return <svg {...common} aria-hidden="true">{paths[name] || paths.overview}</svg>
}

export default function App() {
  const [token, setToken] = useState(() => sessionStorage.getItem('vpnsopr-admin-token') || '')
  const [draftToken, setDraftToken] = useState('')
  const [page, setPage] = useState<Page>('overview')
  const [nodes, setNodes] = useState<NodeRecord[]>([])
  const [selectedNode, setSelectedNode] = useState('')
  const [tunnels, setTunnels] = useState<TunnelRecord[]>([])
  const [routes, setRoutes] = useState<RouteRecord[]>([])
  const [metrics, setMetrics] = useState<NodeMetrics | null>(null)
  const [unreachable, setUnreachable] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [theme, setTheme] = useState(() => localStorage.getItem('vpnsopr-theme') || 'dark')
  const [nodeDialog, setNodeDialog] = useState(false)
  const [tunnelDialog, setTunnelDialog] = useState(false)
  const [routeDialog, setRouteDialog] = useState(false)
  const [newNode, setNewNode] = useState({ name: '', agent_url: '' })
  const [issuedToken, setIssuedToken] = useState('')
  const [query, setQuery] = useState('')
  const [tunnelDraft, setTunnelDraft] = useState({
    type: 'gre', name: '', local: '', remote: '', mtu: '1420', addresses: '',
    vni: '', if_id: '', underlay: '', private_key: '', listen_port: '', peers: '',
  })
  const [routeDraft, setRouteDraft] = useState({ destination: '', gateway: '', device: '', table: '100', metric: '100' })

  const selected = useMemo(() => nodes.find((node) => node.id === selectedNode), [nodes, selectedNode])

  const loadNodes = useCallback(async (accessToken = token) => {
    if (!accessToken) return
    setBusy(true)
    setError('')
    try {
      const data = await request<NodeRecord[]>(accessToken, '/api/v1/nodes')
      setNodes(data)
      setSelectedNode((current) => data.some((node) => node.enabled && node.id === current) ? current : (data.find(n=>n.enabled)?.id || ''))
    } catch (err) {
      setError(err instanceof Error ? err.message : 'دریافت Nodeها ناموفق بود')
      setNodes([])
    } finally {
      setBusy(false)
    }
  }, [token])

  const loadTunnels = useCallback(async (nodeId = selectedNode) => {
    if (!token || !nodeId) { setTunnels([]); return }
    setBusy(true)
    setError('')
    try {
      const data = await request<TunnelRecord[]>(token, `/api/v1/nodes/${nodeId}/tunnels`)
      setTunnels(data)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'دریافت تونل‌ها ناموفق بود')
      setTunnels([])
    } finally {
      setBusy(false)
    }
  }, [token, selectedNode])

  const loadMetrics = useCallback(async (nodeId = selectedNode) => {
    if (!token || !nodeId) { setMetrics(null); return }
    setMetrics(null)
    try {
      const data = await request<NodeMetrics>(token, `/api/v1/nodes/${nodeId}/metrics`)
      setMetrics(data)
    } catch (err) {
      setMetrics(null)
      setError(err instanceof Error ? err.message : 'خواندن metrics ناموفق بود')
    }
  }, [token, selectedNode])

  const loadRoutes = useCallback(async (nodeId = selectedNode) => {
    if (!token || !nodeId) { setRoutes([]); return }
    setBusy(true); setError('')
    try { setRoutes(await request<RouteRecord[]>(token, `/api/v1/nodes/${nodeId}/routes`)) }
    catch (err) { setRoutes([]); setError(err instanceof Error ? err.message : 'دریافت routeها ناموفق بود') }
    finally { setBusy(false) }
  }, [token, selectedNode])

  useEffect(() => { if (token && !token.startsWith("rs_")) void loadNodes(token) }, [token, loadNodes])
  useEffect(() => { if (selectedNode) void loadTunnels(selectedNode) }, [selectedNode, loadTunnels])
  useEffect(() => { if (selectedNode) void loadMetrics(selectedNode) }, [selectedNode, loadMetrics])
  useEffect(() => { if (page === 'routing' && selectedNode) void loadRoutes(selectedNode) }, [page, selectedNode, loadRoutes])
  useEffect(() => {
    if (!token || !nodes.length) { setUnreachable([]); return }
    let cancelled = false
    Promise.all(nodes.filter((node) => node.enabled).map(async (node) => {
      try {
        await request(token, `/api/v1/nodes/${node.id}/tunnels`)
        return null
      } catch { return node.id }
    })).then((results) => { if (!cancelled) setUnreachable(results.filter((id): id is string => Boolean(id))) })
    return () => { cancelled = true }
  }, [token, nodes])
  useEffect(() => { document.documentElement.dataset.theme = theme; localStorage.setItem('vpnsopr-theme', theme) }, [theme])

  async function signIn(event: FormEvent) {
    event.preventDefault()
    if (!draftToken.trim()) { setError('توکن مدیر را وارد کنید'); return }
    try { await request(draftToken.trim(), '/api/v1/studio') }
    catch {setError('توکن نامعتبر است یا سرور در دسترس نیست');return}
    setDraftToken('')
    sessionStorage.setItem('vpnsopr-admin-token', draftToken.trim())
    setToken(draftToken.trim())
    setError('')
  }

  function signOut() {
    sessionStorage.removeItem('vpnsopr-admin-token')
    window.location.reload(); setToken(''); setNodes([]); setTunnels([]); setSelectedNode(''); setPage('overview')
  }

  async function createNode(event: FormEvent) {
    event.preventDefault()
    setBusy(true); setError(''); setNotice('')
    try {
      const created = await request<NodeRecord & { agent_token: string }>(token, '/api/v1/nodes', {
        method: 'POST', body: JSON.stringify(newNode),
      })
      setIssuedToken(created.agent_token)
      setNewNode({ name: '', agent_url: '' })
      await loadNodes()
    } catch (err) {
      setError(err instanceof Error ? err.message : 'ثبت Node ناموفق بود')
    } finally { setBusy(false) }
  }

  async function disableNode(node: NodeRecord) {
    if (!window.confirm(`دسترسی Node «${node.name}» لغو شود؟`)) return
    setBusy(true); setError('')
    try {
      await request(token, `/api/v1/nodes/${node.id}`, { method: 'DELETE' })
      setNotice(`دسترسی ${node.name} لغو شد`)
      await loadNodes()
    } catch (err) { setError(err instanceof Error ? err.message : 'لغو دسترسی ناموفق بود') }
    finally { setBusy(false) }
  }

  async function createTunnel(event: FormEvent) {
    event.preventDefault()
    if (!selectedNode) { setError('ابتدا یک Node انتخاب کنید'); return }
    setBusy(true); setError(''); setNotice('')
    const draft = tunnelDraft
    const payload: Record<string, unknown> = {
      type: draft.type, name: draft.name, mtu: Number(draft.mtu),
      addresses: draft.addresses.split(/[\n,]+/).map((address) => address.trim()).filter(Boolean),
    }
    if (['gre', 'ipip', 'sit', 'gretap', 'vxlan'].includes(draft.type)) { payload.local = draft.local; payload.remote = draft.remote }
    if (draft.type === 'vxlan') payload.vni = Number(draft.vni)
    if (draft.type === 'xfrm') { payload.if_id = Number(draft.if_id); payload.underlay = draft.underlay }
    if (draft.type === 'wireguard') {
      payload.private_key = draft.private_key.trim()
      payload.listen_port = draft.listen_port ? Number(draft.listen_port) : undefined
      try { payload.peers = JSON.parse(draft.peers) }
      catch { setBusy(false); setError('JSON فهرست Peerها معتبر نیست'); return }
    }
    try {
      await request<TunnelRecord>(token, `/api/v1/nodes/${selectedNode}/tunnels`, { method: 'POST', body: JSON.stringify(payload) })
      setTunnelDialog(false)
      setNotice(`تونل ${draft.name} روی ${selected?.name || 'Node'} ساخته شد`)
      setTunnelDraft({ ...draft, name: '', private_key: '', peers: '' })
      await loadTunnels(selectedNode)
    } catch (err) { setError(err instanceof Error ? err.message : 'ساخت تونل ناموفق بود') }
    finally { setBusy(false) }
  }

  async function checkLink(name:string){
    setBusy(true);setError('')
    try {
      const r=await request<{peer_status:string,rx_mbps:number,tx_mbps:number}>(token,'/api/v1/nodes/'+selectedNode+'/tunnels/'+name+'/check',{method:'POST'})
      setNotice(name+' · '+(r.peer_status==='reachable'?'همتا پاسخ داد':r.peer_status==='unsupported'?'نیاز به IPv4 خصوصی /30 یا /31':'پاسخ تأیید نشد')+' · ترافیک جاری RX '+r.rx_mbps.toFixed(3)+' / TX '+r.tx_mbps.toFixed(3)+' Mbps')
    }catch(e){setError(String(e))}finally{setBusy(false)}
  }

  async function deleteTunnel(tunnel: TunnelRecord) {
    if (!selectedNode || !window.confirm(`تونل «${tunnel.name}» حذف شود؟ این تغییر روی کرنل Node اعمال می‌شود.`)) return
    setBusy(true); setError('')
    try {
      await request(token, `/api/v1/nodes/${selectedNode}/tunnels/${encodeURIComponent(tunnel.name)}`, { method: 'DELETE' })
      setNotice(`تونل ${tunnel.name} حذف شد`)
      await loadTunnels(selectedNode)
    } catch (err) { setError(err instanceof Error ? err.message : 'حذف تونل ناموفق بود') }
    finally { setBusy(false) }
  }

  async function createRoute(event: FormEvent) {
    event.preventDefault()
    if (!selectedNode) { setError('ابتدا یک Node انتخاب کنید'); return }
    setBusy(true); setError(''); setNotice('')
    const payload = {
      destination: routeDraft.destination,
      gateway: routeDraft.gateway || undefined,
      device: routeDraft.device,
      table: Number(routeDraft.table),
      metric: Number(routeDraft.metric),
    }
    try {
      await request(token, `/api/v1/nodes/${selectedNode}/routes`, { method: 'POST', body: JSON.stringify(payload) })
      setRouteDialog(false)
      setNotice(`مسیر ${routeDraft.destination} در table ${routeDraft.table} ثبت شد`)
      setRouteDraft({ ...routeDraft, destination: '', gateway: '' })
      await loadRoutes(selectedNode)
    } catch (err) { setError(err instanceof Error ? err.message : 'ثبت route ناموفق بود') }
    finally { setBusy(false) }
  }

  async function deleteRoute(route: RouteRecord) {
    if (!selectedNode || !window.confirm(`مسیر ${route.destination} از table ${route.table} حذف شود؟`)) return
    setBusy(true); setError('')
    try {
      await request(token, `/api/v1/nodes/${selectedNode}/routes`, { method: 'DELETE', body: JSON.stringify(route) })
      setNotice(`مسیر ${route.destination} حذف شد`)
      await loadRoutes(selectedNode)
    } catch (err) { setError(err instanceof Error ? err.message : 'حذف route ناموفق بود') }
    finally { setBusy(false) }
  }

  async function copy(value: string) {
    await navigator.clipboard.writeText(value)
    setNotice('در کلیپ‌بورد کپی شد')
  }

  if (!token) {
    return <main className="login-shell" data-theme={theme}>
      <div className="login-glow" />
      <form className="login-card" onSubmit={signIn}>
        <div className="brand-mark large"><span>V</span><i /></div>
        <div className="eyebrow">KERNEL NETWORK CONTROL</div>
        <h1>VPNSOPR <span>ULTIMATE</span></h1>
        <p>مدیریت سبک تونل‌ها و Nodeهای لینوکس</p>
        <label className="field-label" htmlFor="admin-token">توکن مدیر API</label>
        <input id="admin-token" className="input" type="password" autoComplete="current-password" value={draftToken} onChange={(event) => setDraftToken(event.target.value)} placeholder="ADMIN_API_TOKEN" />
        {error && <div className="inline-error">{error}</div>}
        <button className="button primary full" type="submit">اتصال امن <Icon name="arrow" /></button>
        <small>توکن فقط در نشست مرورگر نگهداری می‌شود.</small>
      </form>
    </main>
  }

  if(token.startsWith('rs_'))return <Studio token={token} node="" exit={signOut} refresh={()=>{}}/>
  const filteredNodes = nodes.filter((node) => `${node.name} ${node.agent_url}`.toLowerCase().includes(query.toLowerCase()))
  const totalRx = tunnels.reduce((sum, item) => sum + (item.rx_bytes || 0), 0)
  const totalTx = tunnels.reduce((sum, item) => sum + (item.tx_bytes || 0), 0)

  return <div className="app-shell" data-theme={theme}>
    <aside className="sidebar">
      <div className="brand"><div className="brand-mark"><span>V</span><i /></div><div><b>VPNSOPR</b><small>ULTIMATE</small></div><span className="version">CORE</span></div>
      <div className="workspace-label">مدیریت شبکه</div>
      <nav className="nav-list" aria-label="منوی اصلی">
        {([['overview', 'نمای کلی', 'overview'], ['nodes', 'سرورها', 'nodes'], ['tunnels', 'تونل‌ها', 'tunnels'], ['routing', 'مسیریابی', 'tunnels'], ['studio','Xray و AI','arrow']] as [Page, string, string][]).map(([key, label, icon]) =>
          <button key={key} className={`nav-item ${page === key ? 'active' : ''}`} onClick={() => { setPage(key); setError('') }}><Icon name={icon} /><span>{label}</span>{key === 'nodes' && <span className="nav-count">{nodes.length}</span>}</button>
        )}
      </nav>
      <div className="sidebar-bottom">
        <div className="connection-card"><span className="pulse-dot"/><div><b>Master متصل است</b><small>API session فعال</small></div></div>
        <div className="sidebar-actions">
          <button className="quiet-button" onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}><Icon name="theme" /> حالت {theme === 'dark' ? 'روشن' : 'تیره'}</button>
          <button className="quiet-button" onClick={signOut}><Icon name="logout" /> خروج امن</button>
        </div>
        <div className="sidebar-footer">ساخته‌شده برای Linux Kernel<br/><span>نسخهٔ پایه · ۰.۱</span></div>
      </div>
    </aside>

    <main className="main-panel">
      <button className="icon-button mobile-exit" aria-label="خروج" onClick={signOut}><Icon name="logout"/></button>
      <header className="topbar">
        <div className="mobile-brand"><div className="brand-mark"><span>V</span><i /></div><b>VPNSOPR</b></div>
        <div className="breadcrumbs"><span>شبکه</span><Icon name="chevron" /><b>{page === 'overview' ? 'نمای کلی' : page === 'nodes' ? 'سرورها' : page === 'tunnels' ? 'مدیریت تونل' : page === 'studio' ? 'Xray و AI' : 'مسیریابی'}</b></div>
        <div className="top-actions">
          <label className="search-box"><Icon name="search" /><input aria-label="جست‌وجو" placeholder="جست‌وجوی Node..." value={query} onChange={(event) => setQuery(event.target.value)} /></label>
          <button className="icon-button" title="به‌روزرسانی" onClick={() => { void loadNodes(); if (selectedNode) { void loadTunnels(selectedNode); void loadMetrics(selectedNode); if (page === 'routing') void loadRoutes(selectedNode) } }}><Icon name="refresh" /></button>
          <div className="admin-chip"><span className="avatar">A</span><span><b>مدیر</b><small>دسترسی کامل</small></span></div>
        </div>
      </header>

      {(error || notice) && <div className={`toast ${error ? 'danger' : 'success'}`} role="status"><span>{error || notice}</span><button onClick={() => { setError(''); setNotice('') }}>×</button></div>}

      {page === 'studio' && <><div className="tunnel-toolbar"><select className="input node-select" value={selectedNode} onChange={e=>setSelectedNode(e.target.value)}>{nodes.filter(n=>n.enabled).map(n=><option key={n.id} value={n.id}>{n.name}</option>)}</select></div><Studio key={selectedNode} token={token} node={selectedNode} exit={signOut} refresh={(name)=>{void loadTunnels();void checkLink(name)}}/></>}
      {page === 'overview' && <section className="content">
        <div className="page-heading"><div><div className="eyebrow">وضعیت زیرساخت</div><h1>نمای کلی شبکه</h1><p>وضعیت واقعی Nodeها و تونل‌های ثبت‌شده در Master</p></div><button className="button primary" onClick={() => { setNodeDialog(true); setIssuedToken('') }}><Icon name="plus" /> افزودن Node</button></div>
        <div className="stat-grid">
          <article className="stat-card"><div className="stat-icon violet"><Icon name="nodes" /></div><span className="stat-label">کل Nodeها</span><strong>{nodes.length}</strong><small>{nodes.filter((node) => node.enabled).length} فعال در Master</small></article>
          <article className="stat-card"><div className="stat-icon cyan"><Icon name="tunnels" /></div><span className="stat-label">تونل‌های Node انتخابی</span><strong>{selectedNode ? tunnels.length : '—'}</strong><small>{selected?.name || 'برای مشاهده Node انتخاب کنید'}</small></article>
          <article className="stat-card"><div className="stat-icon green"><span className="signal-icon">◷</span></div><span className="stat-label">Load سیستم · ۱ دقیقه</span><strong>{metrics ? metrics.load_1m.toFixed(2) : '—'}</strong><small>{metrics ? `${metrics.cpu_cores} هستهٔ CPU · ${metrics.hostname}` : 'دادهٔ واقعی از Node'}</small></article>
          <article className="stat-card"><div className="stat-icon orange"><span className="signal-icon">▤</span></div><span className="stat-label">حافظهٔ مصرف‌شده</span><strong>{metrics ? bytes(metrics.memory_total_bytes - metrics.memory_available_bytes) : '—'}</strong><small>{metrics ? `از ${bytes(metrics.memory_total_bytes)} RAM` : 'دادهٔ واقعی از Node'}</small></article>
        </div>
        {unreachable.length > 0 && <div className="notice-bar"><span className="warning-dot"/> ارتباط با {unreachable.length} Node برقرار نشد. آدرس Agent، TLS و فایروال را بررسی کنید.</div>}
        <div className="section-heading"><div><h2>Nodeهای ثبت‌شده</h2><p>انتخاب Node برای مشاهدهٔ تونل‌های کرنل</p></div><button className="text-button" onClick={() => setPage('nodes')}>همهٔ سرورها <Icon name="chevron" /></button></div>
        <div className="panel-card table-wrap">
          <table><thead><tr><th>سرور</th><th>آدرس Agent</th><th>وضعیت Master</th><th>شناسه</th><th /></tr></thead>
            <tbody>{filteredNodes.slice(0, 6).map((node) => <tr key={node.id}>
              <td><div className="node-name"><span className={`server-glyph ${unreachable.includes(node.id) ? 'offline' : ''}`}><Icon name="nodes" /></span><span><b>{node.name}</b><small>Linux Node</small></span></div></td>
              <td className="mono">{node.agent_url.replace(/^https:\/\//, '')}</td>
              <td><span className={`status-pill ${node.enabled ? 'online' : 'muted'}`}><i />{node.enabled ? 'مجاز' : 'لغوشده'}</span>{unreachable.includes(node.id) && <span className="status-pill muted"><i />Agent در دسترس نیست</span>}</td>
              <td className="mono id-cell">{node.id.slice(0, 8)}…</td>
              <td><button className="small-button" onClick={() => { setSelectedNode(node.id); setPage('tunnels') }}>تونل‌ها <Icon name="chevron" /></button></td>
            </tr>)}
            {nodes.length === 0 && <tr><td colSpan={5}><EmptyState title="هنوز Node ثبت نشده" text="اولین VPS را به Master متصل کنید." action="افزودن Node" onAction={() => setNodeDialog(true)} /></td></tr>}</tbody>
          </table>
          {busy && <div className="table-loading">در حال دریافت اطلاعات...</div>}
        </div>
        <div className="bottom-grid">
          <div className="panel-card health-card"><div className="card-title"><span className="subtle-icon"><Icon name="tunnels" /></span><div><h3>پایش لینک‌ها</h3><p>شمارنده‌های kernel در Node انتخابی</p></div><span className="live-tag"><i/> واقعی</span></div><div className="health-content">{selectedNode ? <div className="traffic-values"><div><small>RX کل</small><b>{bytes(totalRx)}</b></div><div><small>TX کل</small><b>{bytes(totalTx)}</b></div><div><small>تونل</small><b>{tunnels.length}</b></div><div><small>فضای آزاد /</small><b>{metrics ? bytes(metrics.disk_available_bytes) : '—'}</b></div></div> : <EmptyState title="Node انتخاب نشده" text="برای خواندن شمارنده‌ها یک Node ثبت کنید." />}</div></div>
          <div className="panel-card focus-card"><div className="eyebrow">اصل محصول</div><h3>کنترل نزدیک به کرنل</h3><p>مدیریت interfaceهای واقعی با Agent سبک، mTLS و فرمان‌های allowlist شده.</p><div className="focus-line"><span>Master → Node Agent → Linux Netlink</span><span className="focus-check">●</span></div></div>
        </div>
      </section>}

      {page === 'nodes' && <section className="content">
        <div className="page-heading"><div><div className="eyebrow">مدیریت چندسروری</div><h1>سرورها و Nodeها</h1><p>ثبت Node، مشاهدهٔ وضعیت دسترسی و لغو اتصال در Master</p></div><button className="button primary" onClick={() => { setNodeDialog(true); setIssuedToken('') }}><Icon name="plus" /> ثبت سرور</button></div>
        <div className="toolbar"><div className="search-box"><Icon name="search"/><input placeholder="نام یا آدرس سرور" value={query} onChange={(event) => setQuery(event.target.value)} /></div><span className="muted-text">{filteredNodes.length} Node</span></div>
        <div className="node-grid">{filteredNodes.map((node) => <article className="node-card" key={node.id}>
          <div className="node-card-head"><span className={`server-glyph large-glyph ${unreachable.includes(node.id) ? 'offline' : ''}`}><Icon name="nodes" /></span><span className={`status-pill ${node.enabled ? (unreachable.includes(node.id) ? 'muted' : 'online') : 'muted'}`}><i/>{!node.enabled ? 'لغوشده' : unreachable.includes(node.id) ? 'قطع' : 'مجاز'}</span></div>
          <h3>{node.name}</h3><p className="mono">{node.agent_url}</p><div className="node-meta"><span>شناسه</span><code>{node.id.slice(0, 13)}…</code></div><div className="node-card-actions"><button className="button secondary" onClick={() => { setSelectedNode(node.id); setPage('tunnels') }}>مشاهده تونل‌ها <Icon name="chevron" /></button>{node.enabled && <button className="icon-button danger-button" title="لغو دسترسی Node" onClick={() => void disableNode(node)}><Icon name="trash" /></button>}</div>
        </article>)}
          {filteredNodes.length === 0 && <div className="empty-card"><EmptyState title="Node پیدا نشد" text={query ? 'عبارت دیگری را جست‌وجو کنید.' : 'برای شروع، یک Node ثبت کنید.'} action={query ? undefined : 'ثبت Node'} onAction={() => setNodeDialog(true)} /></div>}
        </div>
      </section>}

      {page === 'tunnels' && <section className="content">
        <div className="page-heading"><div><div className="eyebrow">مدیریت کرنل</div><h1>تونل‌ها</h1><p>وضعیت link و شمارنده‌های RX/TX از `iproute2` روی Node</p></div><button className="button primary" disabled={!selectedNode || !selected?.enabled} onClick={() => setTunnelDialog(true)}><Icon name="plus" /> ساخت تونل</button></div>
        <div className="tunnel-toolbar"><label className="field-label">Node فعال</label><select className="input node-select" value={selectedNode} onChange={(event) => setSelectedNode(event.target.value)}><option value="">Node را انتخاب کنید</option>{nodes.filter((node) => node.enabled).map((node) => <option value={node.id} key={node.id}>{node.name} — {node.agent_url}</option>)}</select><button className="icon-button" onClick={() => void loadTunnels()} disabled={!selectedNode}><Icon name="refresh" /></button></div>
        {selected && !selected.enabled && <div className="notice-bar">دسترسی این Node در Master لغو شده است.</div>}
        <div className="panel-card table-wrap tunnel-table"><table><thead><tr><th>اینترفیس</th><th>فناوری</th><th>وضعیت</th><th>MTU</th><th>دریافت RX</th><th>ارسال TX</th><th /></tr></thead><tbody>
          {tunnels.filter((tunnel) => `${tunnel.name} ${tunnel.type}`.toLowerCase().includes(query.toLowerCase())).map((tunnel) => <tr key={tunnel.name}><td className="mono strong-cell">{tunnel.name}</td><td><span className="type-chip">{tunnelLabels[tunnel.type] || tunnel.type}</span></td><td><span className={`status-pill ${tunnel.state === 'UP' || tunnel.flags?.includes('UP') ? 'online' : 'muted'}`}><i/>{tunnel.state || (tunnel.flags?.includes('UP') ? 'UP' : 'DOWN')}</span></td><td className="mono">{tunnel.mtu}</td><td className="mono">{bytes(tunnel.rx_bytes)}</td><td className="mono">{bytes(tunnel.tx_bytes)}</td><td><button className="button secondary" disabled={busy} onClick={()=>void checkLink(tunnel.name)}>بررسی لینک</button><button className="icon-button danger-button" title="حذف تونل" onClick={() => void deleteTunnel(tunnel)}><Icon name="trash" /></button></td></tr>)}
          {tunnels.length === 0 && <tr><td colSpan={7}><EmptyState title={selectedNode ? 'تونلی گزارش نشده' : 'Node انتخاب نشده'} text={selectedNode ? 'اگر Agent متصل باشد، این صفحه فهرست واقعی interfaceهای تونل را نشان می‌دهد.' : 'Node ثبت‌شده را انتخاب کنید.'} action={selectedNode ? 'ساخت تونل' : undefined} onAction={() => setTunnelDialog(true)} /></td></tr>}
        </tbody></table>{busy && <div className="table-loading">در حال خواندن Agent...</div>}</div>
        <div className="footnote">حذف تونل، interface را از کرنل Node حذف می‌کند. قبل از اجرا مسیر مدیریتی و وابستگی‌های شبکه را بررسی کنید.</div>
      </section>}

      {page === 'routing' && <section className="content">
        <div className="page-heading"><div><div className="eyebrow">جدول‌های اختصاصی Linux</div><h1>مسیریابی</h1><p>مشاهده و مدیریت routeهای غیرپیش‌فرض در tableهای 1 تا 252</p></div><button className="button primary" disabled={!selectedNode || !selected?.enabled} onClick={() => setRouteDialog(true)}><Icon name="plus" /> افزودن مسیر</button></div>
        <div className="tunnel-toolbar"><label className="field-label">Node فعال</label><select className="input node-select" value={selectedNode} onChange={(event) => setSelectedNode(event.target.value)}><option value="">Node را انتخاب کنید</option>{nodes.filter((node) => node.enabled).map((node) => <option value={node.id} key={node.id}>{node.name} — {node.agent_url}</option>)}</select><button className="icon-button" onClick={() => void loadRoutes()} disabled={!selectedNode}><Icon name="refresh" /></button></div>
        <div className="panel-card table-wrap tunnel-table"><table><thead><tr><th>مقصد</th><th>Gateway</th><th>اینترفیس</th><th>Table</th><th>Metric</th><th /></tr></thead><tbody>
          {routes.filter((route) => `${route.destination} ${route.gateway || ''} ${route.device}`.toLowerCase().includes(query.toLowerCase())).map((route) => <tr key={`${route.table}-${route.destination}-${route.device}-${route.metric}`}><td className="mono strong-cell">{route.destination}</td><td className="mono">{route.gateway || '—'}</td><td className="mono">{route.device}</td><td className="mono">{route.table}</td><td className="mono">{route.metric}</td><td><button className="icon-button danger-button" title="حذف مسیر" onClick={() => void deleteRoute(route)}><Icon name="trash" /></button></td></tr>)}
          {routes.length === 0 && <tr><td colSpan={6}><EmptyState title={selectedNode ? 'مسیر اختصاصی گزارش نشده' : 'Node انتخاب نشده'} text={selectedNode ? 'Agent فقط routeهای custom table را نمایش می‌دهد.' : 'Node ثبت‌شده را انتخاب کنید.'} action={selectedNode ? 'افزودن مسیر' : undefined} onAction={() => setRouteDialog(true)} /></td></tr>}
        </tbody></table>{busy && <div className="table-loading">در حال خواندن جدول‌های مسیر...</div>}</div>
        <div className="footnote">default route و tableهای main/local در این API قابل تغییر نیستند. این فاز Policy Rule و failover خودکار ندارد؛ route ثبت‌شده در custom table ممکن است تا افزودن rule جداگانه استفاده نشود.</div>
      </section>}
    </main>

    {nodeDialog && <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget && !issuedToken) setNodeDialog(false) }}><section className="modal-card" role="dialog" aria-modal="true" aria-labelledby="node-modal-title">
      <div className="modal-heading"><div><div className="eyebrow">افزودن به Master</div><h2 id="node-modal-title">ثبت Node جدید</h2></div><button className="icon-button" onClick={() => { setNodeDialog(false); setIssuedToken('') }}>×</button></div>
      {!issuedToken ? <form onSubmit={createNode} className="form-stack"><label>نام سرور<input className="input" required maxLength={80} value={newNode.name} onChange={(event) => setNewNode({ ...newNode, name: event.target.value })} placeholder="edge-01" /></label><label>آدرس HTTPS Agent<input className="input mono" required type="url" value={newNode.agent_url} onChange={(event) => setNewNode({ ...newNode, agent_url: event.target.value })} placeholder="https://203.0.113.10:9443" /></label><div className="form-hint">گواهی Agent باید به CA تنظیم‌شده در Master متصل باشد. فایروال Node فقط Master را مجاز کند.</div><button className="button primary full" disabled={busy}>ثبت و ساخت توکن Node</button></form> : <div className="token-result"><div className="token-warning"><span>!</span><div><b>توکن فقط همین‌بار نمایش داده می‌شود</b><small>آن را در `/etc/vpnsopr-agent.env` روی Node ذخیره کنید.</small></div></div><label className="field-label">توکن Agent</label><div className="copy-field"><code>{issuedToken}</code><button className="icon-button" onClick={() => void copy(issuedToken)}><Icon name="copy" /></button></div><button className="button secondary full" onClick={() => { setNodeDialog(false); setIssuedToken('') }}>ذخیره شد، بستن</button></div>}
    </section></div>}

    {tunnelDialog && <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) setTunnelDialog(false) }}><section className="modal-card wide-modal" role="dialog" aria-modal="true" aria-labelledby="tunnel-modal-title">
      <div className="modal-heading"><div><div className="eyebrow">اعمال مستقیم روی Linux</div><h2 id="tunnel-modal-title">ساخت اینترفیس تونل</h2></div><button className="icon-button" onClick={() => setTunnelDialog(false)}>×</button></div>
      <form onSubmit={createTunnel} className="form-stack"><div className="form-grid"><label>فناوری<select className="input" value={tunnelDraft.type} onChange={(event) => setTunnelDraft({ ...tunnelDraft, type: event.target.value })}>{Object.entries(tunnelLabels).map(([key, label]) => <option value={key} key={key}>{label}</option>)}</select></label><label>نام interface<input className="input mono" required maxLength={15} value={tunnelDraft.name} onChange={(event) => setTunnelDraft({ ...tunnelDraft, name: event.target.value })} placeholder="gre-edge1" /></label></div>
        {['gre', 'ipip', 'sit', 'gretap', 'vxlan'].includes(tunnelDraft.type) && <div className="form-grid"><label>IP محلی<input className="input mono" required value={tunnelDraft.local} onChange={(event) => setTunnelDraft({ ...tunnelDraft, local: event.target.value })} placeholder="192.0.2.10" /></label><label>IP مقصد<input className="input mono" required value={tunnelDraft.remote} onChange={(event) => setTunnelDraft({ ...tunnelDraft, remote: event.target.value })} placeholder="198.51.100.20" /></label></div>}
        {tunnelDraft.type === 'vxlan' && <label>VNI<input className="input mono" required type="number" min="1" max="16777215" value={tunnelDraft.vni} onChange={(event) => setTunnelDraft({ ...tunnelDraft, vni: event.target.value })} placeholder="1001" /></label>}
        {tunnelDraft.type === 'xfrm' && <div className="form-grid"><label>شناسه XFRM<input className="input mono" required type="number" min="1" value={tunnelDraft.if_id} onChange={(event) => setTunnelDraft({ ...tunnelDraft, if_id: event.target.value })} /></label><label>اینترفیس Underlay<input className="input mono" required value={tunnelDraft.underlay} onChange={(event) => setTunnelDraft({ ...tunnelDraft, underlay: event.target.value })} placeholder="eth0" /></label></div>}
        {tunnelDraft.type === 'wireguard' && <><label>کلید خصوصی<input className="input mono" required type="password" autoComplete="new-password" value={tunnelDraft.private_key} onChange={(event) => setTunnelDraft({ ...tunnelDraft, private_key: event.target.value })} placeholder="Base64 WireGuard private key" /></label><div className="form-grid"><label>پورت شنود<input className="input mono" type="number" min="1" max="65535" value={tunnelDraft.listen_port} onChange={(event) => setTunnelDraft({ ...tunnelDraft, listen_port: event.target.value })} placeholder="51820" /></label><label>آدرس‌های interface<input className="input mono" value={tunnelDraft.addresses} onChange={(event) => setTunnelDraft({ ...tunnelDraft, addresses: event.target.value })} placeholder="10.20.0.1/24" /></label></div><label>Peers به‌شکل JSON<textarea className="input code-area" required rows={5} value={tunnelDraft.peers} onChange={(event) => setTunnelDraft({ ...tunnelDraft, peers: event.target.value })} placeholder={'[{"public_key":"...","endpoint":"198.51.100.20:51820","allowed_ips":["10.20.0.2/32"],"persistent_keepalive":25}]'} /></label><div className="form-hint">کلید خصوصی به Agent رمز‌شده ارسال می‌شود؛ در تاریخچه و command line ذخیره نمی‌شود.</div></>}
        <div className="form-grid"><label>MTU<input className="input mono" required type="number" min="576" max="9000" value={tunnelDraft.mtu} onChange={(event) => setTunnelDraft({ ...tunnelDraft, mtu: event.target.value })} /></label>{tunnelDraft.type !== 'wireguard' && <label>آدرس‌های interface<input className="input mono" value={tunnelDraft.addresses} onChange={(event) => setTunnelDraft({ ...tunnelDraft, addresses: event.target.value })} placeholder="10.20.0.1/30" /></label>}</div>
        <div className="form-hint warning-hint">این درخواست interface را واقعاً در کرنل ایجاد می‌کند. در صورت قطع مسیر مدیریتی، دسترسی خارج از باند لازم است.</div><div className="modal-actions"><button type="button" className="button secondary" onClick={() => setTunnelDialog(false)}>انصراف</button><button className="button primary" disabled={busy}>اعتبارسنجی و ساخت</button></div>
      </form>
    </section></div>}

    {routeDialog && <div className="modal-backdrop" onMouseDown={(event) => { if (event.target === event.currentTarget) setRouteDialog(false) }}><section className="modal-card" role="dialog" aria-modal="true" aria-labelledby="route-modal-title">
      <div className="modal-heading"><div><div className="eyebrow">Linux route add</div><h2 id="route-modal-title">ثبت مسیر اختصاصی</h2></div><button className="icon-button" onClick={() => setRouteDialog(false)}>×</button></div>
      <form onSubmit={createRoute} className="form-stack"><label>شبکهٔ مقصد<input className="input mono" required value={routeDraft.destination} onChange={(event) => setRouteDraft({ ...routeDraft, destination: event.target.value })} placeholder="10.40.0.0/16" /></label><label>Gateway (اختیاری)<input className="input mono" value={routeDraft.gateway} onChange={(event) => setRouteDraft({ ...routeDraft, gateway: event.target.value })} placeholder="192.0.2.1" /></label><label>اینترفیس خروجی<input className="input mono" required value={routeDraft.device} onChange={(event) => setRouteDraft({ ...routeDraft, device: event.target.value })} placeholder="wg-edge1" /></label><div className="form-grid"><label>Table ID<input className="input mono" type="number" min="1" max="252" required value={routeDraft.table} onChange={(event) => setRouteDraft({ ...routeDraft, table: event.target.value })} /></label><label>Metric<input className="input mono" type="number" min="1" required value={routeDraft.metric} onChange={(event) => setRouteDraft({ ...routeDraft, metric: event.target.value })} /></label></div><div className="form-hint warning-hint">فقط route غیرپیش‌فرض در table اختصاصی 1 تا 252 ثبت می‌شود. main table و policy rule تغییر نمی‌کند.</div><div className="modal-actions"><button type="button" className="button secondary" onClick={() => setRouteDialog(false)}>انصراف</button><button className="button primary" disabled={busy}>اعتبارسنجی و ثبت</button></div></form>
    </section></div>}
  </div>
}

function EmptyState({ title, text, action, onAction }: { title: string; text: string; action?: string; onAction?: () => void }) {
  return <div className="empty-state"><span className="empty-orbit"><Icon name="tunnels" /></span><b>{title}</b><p>{text}</p>{action && <button className="text-button" onClick={onAction}>{action} <Icon name="chevron" /></button>}</div>
}
