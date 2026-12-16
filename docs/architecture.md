# معماری فاز اول VPNSOPR ULTIMATE

## اجزای مستقر

```text
Browser/Admin
    │ HTTPS (TLS termination at reverse proxy)
    ▼
Master API (FastAPI) ───── PostgreSQL
    │ HTTPS + mTLS + per-node bearer token
    ▼
Node Agent (Go, root/capabilities) ───── iproute2 / wg
    │
    ▼
Linux kernel network interfaces
```

Master مالک API، ثبت Node و audit است. Agent تنها جزء دارای دسترسی شبکهٔ کرنل است. ارتباط Master به Agent باید HTTPS باشد، گواهی کلاینت Master در Node بررسی شود، گواهی Agent در Master با CA تنظیم‌شده اعتبارسنجی شود و bearer token مستقل Node هم بررسی شود. پنل در همان سرویس Master به‌صورت فایل ایستا ارائه می‌شود تا سرویس وب جداگانه و مصرف حافظهٔ اضافه نداشته باشد.

## ساختار پوشه‌ها

```text
backend/
  app/main.py                 FastAPI routes and dependency wiring
  app/config.py               environment settings
  app/database.py             SQLAlchemy engine/session
  app/models.py               Node and audit records
  app/schemas.py              validated request/response types
  app/security.py             admin and per-node token handling
  app/agent_client.py         HTTPS/mTLS client
  app/service.py              tunnel orchestration and audit
  migrations/                 Alembic schema history
  tests/                      unit and API tests
frontend/
  src/App.tsx                  Persian RTL panel connected to the API
  src/styles.css               responsive dark/light design system
agent/
  cmd/vpnsopr-agent/          executable entry point
  internal/api/               TLS HTTP endpoints
  internal/network/           validation, iproute2 builder and runner
```

## مدل داده

### `nodes`

- `id`: UUID primary key، هویت پایدار Node.
- `name`: نام نمایشی یکتا.
- `agent_url`: آدرس HTTPS Agent.
- `agent_token_ciphertext`: توکن bearer رمز‌شده با Fernet و کلیدی که خارج از DB نگهداری می‌شود.
- `enabled`: امکان لغو دسترسی Node.
- `created_at`, `updated_at`: زمان UTC.

### `audit_events`

- `id`, `created_at`: شناسه و زمان UTC.
- `actor`: در فاز نخست `admin`.
- `node_id`: Node هدف، در صورت وجود.
- `action`: عملیات ثابت مانند `tunnel.create` یا `tunnel.delete`.
- `resource`: نام اینترفیس.
- `outcome`: `success` یا `failure`.
- `details`: اطلاعات غیرحساس درخواست؛ کلید خصوصی، توکن و headerها ثبت نمی‌شوند.

## API فاز اول

همهٔ مسیرهای `/api/v1` نیازمند `Authorization: Bearer <ADMIN_API_TOKEN>` هستند.

| Method | Path | کار |
|---|---|---|
| `GET` | `/healthz` | liveness Master، بدون اسرار |
| `GET` | `/api/v1/nodes` | فهرست Nodeها (بدون توکن) |
| `POST` | `/api/v1/nodes` | ثبت Node و نمایش یک‌بارهٔ bearer token |
| `DELETE` | `/api/v1/nodes/{id}` | لغو Node در Master |
| `GET` | `/api/v1/nodes/{id}/tunnels` | فهرست تونل‌های Agent |
| `POST` | `/api/v1/nodes/{id}/tunnels` | ساخت تونل |
| `DELETE` | `/api/v1/nodes/{id}/tunnels/{name}` | حذف تونل شناخته‌شده |
| `GET` | `/api/v1/nodes/{id}/routes` | فهرست routeهای tableهای اختصاصی 1 تا 252 |
| `POST` | `/api/v1/nodes/{id}/routes` | افزودن route غیرپیش‌فرض در table اختصاصی |
| `DELETE` | `/api/v1/nodes/{id}/routes` | حذف route مشخص با تطبیق tuple کامل |
| `GET` | `/api/v1/nodes/{id}/metrics` | CPU load، RAM، disk، uptime و شمارنده‌های kernel از Agent |

قالب ساخت تونل:

```json
{
  "type": "gre",
  "name": "gre-edge1",
  "local": "192.0.2.10",
  "remote": "198.51.100.20",
  "mtu": 1400,
  "addresses": ["10.20.0.1/30"]
}
```

`type` یکی از `wireguard`, `gre`, `ipip`, `sit`, `vxlan`, `gretap`, `xfrm` است. WireGuard به کلید خصوصی و حداقل یک peer نیاز دارد؛ برای VXLAN فیلد `vni` لازم است. برای XFRM فیلدهای `if_id` و `underlay` لازم‌اند. Interface name، IPها، prefixها، MTU و نوع تونل در هر دو لایه Master و Agent اعتبارسنجی می‌شوند.

## عملیات شبکه و ایمنی

Agent ورودی را به آرایهٔ آرگومان‌های ثابت تبدیل می‌کند و از `exec.CommandContext` استفاده می‌کند؛ هیچ `sh -c` یا دستور دلخواهی در API وجود ندارد. مهلت هر فرمان محدود است. ساخت شامل `ip link add`, افزودن address، تنظیم MTU و `ip link set up` است. در شکست مراحل پس از ساخت، Agent اینترفیس را پاک می‌کند. حذف فقط برای linkهایی ممکن است که `ip -json -details` نوع آن‌ها را به عنوان تونل شناخته‌شده گزارش کند.

فاز فعلی فقط routeهای unicast غیرپیش‌فرض را در tableهای اختصاصی مدیریت می‌کند؛ tableهای main/local/default و default route رد می‌شوند. Policy rule CRUD، مسیر پشتیبان و failover خودکار هنوز در فاز بعدی هستند. XFRM interface ساخته می‌شود، اما SA و policy کامل IPsec در فاز بعدی طراحی خواهند شد. WireGuard key فقط در فایل موقت mode `0600` به `wg` داده می‌شود و در آرگومان فرمان یا audit ذخیره نمی‌شود.

## امنیت و استقرار

- `ADMIN_API_TOKEN`, Fernet key و کلیدهای TLS از secret manager یا فایل‌های خارج از Git تزریق می‌شوند.
- master برای هر Agent فقط TLS معتبر می‌پذیرد؛ TLS verification خاموش نمی‌شود.
- Agent بدون client certificate و bearer token معتبر، عملیات را رد می‌کند.
- Agent را در معرض اینترنت عمومی قرار ندهید؛ دسترسی ورودی را به Master محدود کنید.
- Agent با `CAP_NET_ADMIN` در سرویس systemd اجرا می‌شود و خانوادهٔ آدرس `AF_NETLINK` فقط برای `iproute2` مجاز است.
- ایجاد یا حذف link، تغییر واقعی کرنل است. API در فاز اول فقط در نقش مدیر اجرا می‌شود و action/outcome را audit می‌کند.

## فازهای بعدی

فایل [ROADMAP.md](ROADMAP.md) ترتیب پیاده‌سازی routing، monitoring، VPN/Xray، reseller/sales و installer را ثبت می‌کند. پنل پایهٔ Node/Tunnel در فاز اول فعال است؛ بخش‌های دیگر تا زمان پیاده‌سازی به عنوان قابلیت تکمیل‌شده معرفی نمی‌شوند.
