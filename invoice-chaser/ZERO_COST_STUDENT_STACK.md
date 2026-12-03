# ZERO-COST STUDENT & FREELANCER INFRASTRUCTURE STACK ($0/MONTH)

## 1. STACK SELECTION RATIONALE (NO PAID INFRASTRUCTURE REQUIRED)
To ship and sell this SaaS with **$0 upfront spend** while leveraging GitHub Student Developer Pack benefits and generous free tiers, use the following exact production stack:

| Layer | Selected Service | Cost | Free Tier / Student Benefit Limits | Why This Wins Over Alternatives |
| :--- | :--- | :--- | :--- | :--- |
| **Domain** | **.tech Domain** (via GitHub Student Pack or CodeChef promo) | **$0** (1 yr) | Free 1-year `.tech` registration (disable auto-renew immediately) | Zero DNS cost; professional B2B domain ready for DKIM/SPF email authentication |
| **Frontend Hosting** | **Cloudflare Pages** or **Vercel Hobby** | **$0/mo** | Unlimited bandwidth (Cloudflare Pages) / 100GB (Vercel), automatic SSL, preview deploys | Zero cold starts, instant global CDN, native Next.js/React support |
| **Backend & Cron Worker** | **Koyeb (Free Web Service)** or **Render + UptimeRobot** | **$0/mo** | Koyeb gives 1 always-on nano instance (512MB RAM, no sleep) without a credit card; Render Free sleeps after 15m idle unless pinged by UptimeRobot every 5m | Koyeb does not sleep on its free tier, keeping the Go 15-minute reminder cron worker alive 24/7 |
| **PostgreSQL Database** | **Neon.tech** or **Supabase** | **$0/mo** | Neon: 0.5 GB storage, 190 compute hours/mo, branching; Supabase: 500 MB storage, unlimited API requests | Full standard PostgreSQL 16 supporting `FOR UPDATE SKIP LOCKED` and ACID transactions |
| **Transactional Email** | **Resend** | **$0/mo** | 3,000 emails/month (100/day) + 1 custom domain with full SPF/DKIM | Highest inbox placement for invoice reminders; clean REST API; zero credit card needed |
| **SaaS Billing & Taxes (MoR)** | **Dodo Payments** or **Lemon Squeezy** | **$0/mo** (pay-per-sale fee only) | No monthly fee; handles global VAT/GST & Indian exporter compliance as Merchant of Record | Lets an Indian solo student/freelancer sell globally via cards/UPI/PayPal without upfront GST/company registration |
| **Error Monitoring & Uptime** | **BetterStack / UptimeRobot** | **$0/mo** | 5-minute HTTP `/healthz` checks + instant email/Telegram downtime alerts | Guarantees you know immediately if the worker or DB drops |

---

## 2. GITHUB STUDENT DEVELOPER PACK BENEFITS TO CLAIM NOW
Log into `education.github.com/pack` with your verified student account and activate these exact perks:
1. **Free `.tech` Domain (1 Year):** Claim via the `.tech` partner offer in the Student Pack (or use your existing claimed `.tech` domain). Immediately turn off auto-renewal in the registrar dashboard so no card charge ever triggers.
2. **DigitalOcean ($200 Credit for 1 Year):** Optional backup host—if you ever need a dedicated $4–$6/mo Linux Droplet + managed cron worker, your $200 student credit covers 100% of hosting for a full year.
3. **Namecheap / .me / .live Domains:** Backup domains if you want separate staging vs. production domains.
4. **MongoDB / Heroku / Azure Credits:** Use your existing Azure student/lab familiarity only if needed; **Neon + Koyeb + Cloudflare Pages** requires zero credit card and avoids accidental billing burn.

---

## 3. PRODUCTION DEPLOYMENT TOPOLOGY ($0 ARCHITECTURE)
1. **Frontend (`app.yourdomain.tech`):** Deployed on **Cloudflare Pages** (Next.js static/edge build).
2. **Go API + Worker (`api.yourdomain.tech`):** Single compiled Go binary deployed on **Koyeb Free Tier** (or DigitalOcean $4 Droplet using Student Pack $200 credit). Runs HTTP server + internal 15-minute `robfig/cron` ticker in one process.
3. **Database:** **Neon.tech** PostgreSQL instance in Singapore (`ap-southeast-1`) or Mumbai (`ap-south-1`) for low latency.
4. **Email Authentication (`yourdomain.tech`):** Add Resend's 3 DNS records (`SPF`, `DKIM`, `DMARC`) in Cloudflare DNS so client payment reminders land in the Primary Inbox, never Spam.
5. **Checkout Links (`yourdomain.tech/pricing`):** Embed **Dodo Payments** or **Lemon Squeezy** checkout links for the **$19/mo Pro Plan** and **$69 Lifetime Deal**, wired to `/webhooks/billing` to upgrade `users.plan_tier` automatically on purchase.

---

## 4. COST GUARDRAILS (STRICT $0 ENFORCEMENT)
- **Never attach a credit card to usage-based cloud services** (AWS/GCP) for this MVP—use flat free-tier services (**Neon**, **Koyeb**, **Cloudflare Pages**, **Resend**) or capped student credits (**DigitalOcean $200 Pack**).
- **Rate-Limit Outbound Emails in Code:** Enforce a hard application-level cap of `90 emails/day` on the free Resend tier (`100/day` limit) with a safety buffer so automated retries never exhaust quota or trigger overage blocks.
- **Database Storage Hygiene:** Auto-delete raw uploaded CSV/PDF files immediately after parsing invoice rows into PostgreSQL so database size stays well under `50 MB` (10% of the `500 MB` free limit).