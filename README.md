# VPNSOPR ULTIMATE

پلتفرم سبک مدیریت تونل‌های کرنل و سرورهای چندگانه. نسخهٔ آغازین شامل API مرکزی، پنل فارسی RTL، ثبت Node، تونل واقعی روی لینوکس، routeهای محدود به table اختصاصی و metrics زنده است.

> این نسخه هستهٔ شبکه است و هنوز سامانهٔ فروش، پنل React، بات تلگرام، RBAC کامل یا ماژول VPN/Xray را ارائه نمی‌دهد. وضعیت و فازهای بعدی در [نقشهٔ راه](docs/ROADMAP.md) آمده است.

## معماری فعلی

- `backend/`: API مرکزی FastAPI، ثبت Node، رمزگذاری توکن Node در پایگاه داده و ثبت ممیزی.
- `agent/`: عامل Go با HTTPS و احراز هویت mTLS؛ دستورات محدود `iproute2` را بدون shell اجرا می‌کند.
- `frontend/`: پنل سبک React با اتصال به API واقعی Master.
- `docs/architecture.md`: مدل داده، قرارداد API، مدل امنیتی و نقشهٔ فازها.
- `docker-compose.yml`: اجرای Master با PostgreSQL.

## پیش‌نیازها

- Docker و Docker Compose برای Master
- سرور با حداقل هدف طراحی 1 vCPU و 1GB RAM، برای بار کم تا متوسط
- Linux با `iproute2` برای Node
- WireGuard: ابزار `wg` و پشتیبانی WireGuard در کرنل
- Go 1.22+ برای ساخت Agent از سورس
- گواهی TLS سرور Agent و گواهی کلاینت Master، صادرشده از CAهای مورداعتماد دو طرف

## اجرای Master

ابتدا رازها را بسازید و فایل محیطی را تنظیم کنید:

```sh
cp .env.example .env
python3 -c 'import secrets; print(secrets.token_urlsafe(48))'
python3 -c 'from cryptography.fernet import Fernet; print(Fernet.generate_key().decode())'
```

مقدار اول را در `ADMIN_API_TOKEN` و مقدار دوم را در `NODE_TOKEN_ENCRYPTION_KEY` قرار دهید. مسیر گواهی‌های کلاینت Master و CA مربوط به گواهی Agentها را نیز تنظیم کنید. سپس:

رمز دیتابیس را نیز در `POSTGRES_PASSWORD` بگذارید؛ برای آن از رشتهٔ URL-safe استفاده کنید. گواهی‌ها را در پوشهٔ `secrets/` قرار دهید. کلید خصوصی و `.env` را در Git اضافه نکنید.

```sh
docker compose up --build -d
```

سلامت سرویس: `GET /healthz`. مستندات تعاملی API در `/docs` در دسترس است. برای محیط واقعی، TLS ورودی Master را پشت reverse proxy امن فعال کنید.
پنل فارسی از مسیر ریشهٔ Master در دسترس است. برای ورود، `ADMIN_API_TOKEN` را در فرم وارد کنید؛ توکن فقط در `sessionStorage` مرورگر می‌ماند.

## ثبت Node

```sh
curl --fail --silent --show-error \
  -H "Authorization: Bearer $ADMIN_API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"edge-01","agent_url":"https://203.0.113.10:9443"}' \
  http://MASTER_HOST:8000/api/v1/nodes
```

پاسخ شامل `id` و `agent_token` است. توکن فقط در پاسخ ثبت اولیه نمایش داده می‌شود. آن را در فایل محیطی Agent با مجوز `0600` قرار دهید؛ Master نسخهٔ رمزگذاری‌شده را در DB ذخیره می‌کند. مقدار `agent_url` باید از Master قابل دسترسی باشد و به HTTPS ختم شود.

## راه‌اندازی Agent روی Node

نمونهٔ فایل `/etc/vpnsopr-agent.env` (با مجوز `0600`):

```sh
VPNSOPR_LISTEN_ADDR=0.0.0.0:9443
VPNSOPR_AGENT_TOKEN=توکن_ثبت_شده
VPNSOPR_TLS_CERT=/etc/vpnsopr/agent.crt
VPNSOPR_TLS_KEY=/etc/vpnsopr/agent.key
VPNSOPR_MASTER_CLIENT_CA=/etc/vpnsopr/master-client-ca.crt
```

Agent باید با capability محدود `CAP_NET_ADMIN` اجرا شود تا `iproute2` بتواند اینترفیس‌ها را مدیریت کند. نصب و سرویس systemd در `agent/install.sh` آمده است. فایروال Node را طوری تنظیم کنید که پورت Agent فقط از Master پذیرفته شود.

ساخت دستی:

```sh
cd agent
go test ./...
./build.sh
```

اسکریپت پیش‌فرض یک باینری فشردهٔ Linux/amd64 و بدون وابستگی C می‌سازد؛ برای ARM64 از `GOARCH=arm64 ./build.sh` استفاده کنید.

## عملیات تونل

نمونهٔ ساخت GRE:

```sh
curl --fail --silent --show-error \
  -H "Authorization: Bearer $ADMIN_API_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"type":"gre","name":"gre-edge1","local":"192.0.2.10","remote":"198.51.100.20","mtu":1400,"addresses":["10.20.0.1/30"]}' \
  http://MASTER_HOST:8000/api/v1/nodes/NODE_ID/tunnels
```

نوع‌های پیاده‌سازی‌شده: `wireguard`, `gre`, `ipip`, `sit`, `vxlan`, `gretap`, `xfrm`. WireGuard با `wg` کلید و peer را پیکربندی می‌کند؛ کلید خصوصی در فایل موقت با مجوز `0600` نوشته، از خط فرمان حذف، و پس از پیکربندی پاک می‌شود. عملیات ساخت ابتدا ورودی را اعتبارسنجی می‌کند، سپس اینترفیس، آدرس‌ها، MTU و وضعیت link را تنظیم می‌کند. در صورت شکست میانهٔ کار، اینترفیس تازه‌ساخته‌شده حذف می‌شود. حذف فقط برای اینترفیس‌هایی انجام می‌شود که Agent نوع تونل آن‌ها را تشخیص دهد.

موتور Routing فعلی routeهای غیرپیش‌فرض را در table اختصاصی مدیریت می‌کند و tableهای اصلی سیستم را تغییر نمی‌دهد. Agent همچنین metrics واقعی CPU load، حافظه، دیسک، uptime و ترافیک interfaceها را ارائه می‌دهد؛ endpoint `/metrics` خروجی Prometheus می‌دهد و به mTLS و توکن Node نیاز دارد.

## توسعه و تست

```sh
cd backend
uv sync --extra dev
uv run pytest
```

```sh
cd frontend
npm ci
npm run build
```

برای توسعهٔ UI، API را روی `localhost:8000` اجرا کنید و سپس در ترمینال دیگر `cd frontend && npm run dev` بزنید؛ Vite مسیرهای `/api` و `/healthz` را به Master هدایت می‌کند.

تست‌های Agent سازندهٔ فرمان را بررسی می‌کنند و هیچ تغییر شبکه‌ای انجام نمی‌دهند. تست integration روی Linux واقعی نیازمند VM آزمایشی مجزا، دسترسی `CAP_NET_ADMIN` و تونل‌های غیرتولیدی است.

## امنیت و محدودیت‌ها

- Agent فقط فرمان‌های ثابت و آرگومان‌های اعتبارسنجی‌شده را با `exec.CommandContext` اجرا می‌کند؛ ورودی کاربر به shell سپرده نمی‌شود.
- HTTPS با گواهی کلاینت الزامی است. احراز هویت bearer نیز برای توکن یکتای هر Node انجام می‌شود.
- عملیات تغییر شبکه در این فاز فقط برای مدیر API قابل دسترسی است و در جدول ممیزی ثبت می‌شود.
- گواهی‌ها و کلیدها باید خارج از Git مدیریت شوند. فایل `.env` و کلید خصوصی را commit نکنید.
- کلید خصوصی WireGuard در ممیزی یا خط فرمان ثبت نمی‌شود و فقط برای اعمال تنظیم به Agent ارسال می‌شود.
- ساخت XFRM interface انجام می‌شود؛ مدیریت کامل SA/Policy رمزنگاری‌شدهٔ IPsec در فاز Routing/IPsec است.
- روی Node واقعی، هر عملیات شبکه می‌تواند ارتباط را قطع کند. ابتدا در محیط آزمایشگاهی اجرا کنید.

## اجرای سبک روی VPS کوچک

برای VPS یک‌هسته‌ای با 1GB RAM، Master با یک worker اجرا می‌شود، فرانت‌اند به فایل ایستا build و با همان API سرو می‌شود، و Redis/Grafana الزامی نیست. PostgreSQL در Compose به 384MB، 20 اتصال و حافظهٔ کاری محدود شده؛ API نیز سقف 384MB دارد. Node Agent یک باینری Go مستقل است و روی Master اجرا نمی‌شود. این پیکربندی برای بار کم تا متوسط طراحی شده؛ مصرف واقعی باید روی VPS مقصد و با بار کاری شما سنجیده شود.

اصل طراحی، تمرکز روی kernel networking و مدیریت چند Node با سرویس‌های کمینه است. هنوز بنچمارک معتبری برای ادعای سریع‌تر بودن از 3x-ui نداریم.

## زبان

مستندات آغازین فارسی است. رابط نسخهٔ آغازین فارسی و RTL است؛ زبان انگلیسی و سایر صفحات مدیریتی در فازهای بعدی اضافه می‌شوند.
