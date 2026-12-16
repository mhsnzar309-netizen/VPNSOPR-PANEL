# نقشهٔ راه توسعه

## فاز ۱ — هستهٔ تونل و Node (این commit)

- [x] API مرکزی و مدیریت اولیه Node
- [x] توکن یکتای Node، ذخیرهٔ رمز‌شده و ثبت ممیزی
- [x] ارتباط HTTPS با mTLS و bearer token
- [x] مشاهده، ساخت و حذف تونل‌های کرنل از طریق `iproute2`
- [x] پیکربندی واقعی WireGuard با کلید و peer از طریق `wg`
- [x] پنل RTL سبک برای Node و Tunnel
- [x] تست‌های واحد بدون دسترسی واقعی به شبکه

## فاز ۲ — Routing و پایش (پایه پیاده‌سازی شده)

- [x] CRUD route در table اختصاصی با اعتبارسنجی و جلوگیری از default route
- [x] Metrics واقعی Node از `/proc`, filesystem و `iproute2`؛ endpoint JSON و Prometheus
- [ ] Policy rule CRUD با پیش‌نمایش و rollback
- [ ] قفل مدیریتی، health check مسیر، failover و ثبت تغییرات
- [ ] هشدارهای Node/Tunnel/CPU/Disk و history ذخیره‌شده
- [ ] ماندگاری snapshotها و تاریخچهٔ مصرف

## فاز ۳ — مدیریت VPN

- [ ] Adapterهای Xray و WireGuard peer با محدودیت حجم/انقضا
- [ ] تولید اشتراک و QR، مصرف هر کاربر و lifecycle سرویس
- [ ] امنیت secretها و گزارش audit برای عملیات کاربر

## فاز ۴ — پنل و هویت

- [ ] React + TypeScript، فارسی/انگلیسی، RTL و حالت روشن/تیره
- [ ] احراز هویت وب، MFA، RBAC و جداسازی tenant/reseller
- [ ] صفحهٔ توپولوژی و داشبورد زنده

## فاز ۵ — فروش و یکپارچه‌سازی

- [ ] محصول، سفارش، پرداخت، کیف‌پول، تخفیف و تراکنش
- [ ] نمایندگی چندسطحی و محدودیت دسترسی
- [ ] بات تلگرام با مجوزهای محدود و اعلان‌ها
- [ ] دستیار شبکهٔ فقط-پیشنهاددهنده با تأیید مدیر

## فاز ۶ — استقرار تجاری

- [ ] Installer امن Ubuntu 22.04/24.04 و حالت Web-only
- [ ] backup/restore، ارتقای Agent، چرخش کلید و health checks
- [ ] تست integration در VMهای لینوکس و hardening عملیاتی
- [ ] مستندات کامل API، نصب، بازیابی و راهنمای مدیر
