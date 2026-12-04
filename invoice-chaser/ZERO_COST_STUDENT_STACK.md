# ZERO-COST STUDENT & FREELANCER INFRASTRUCTURE STACK ($0/MONTH)

## 1. Original hosting and provider candidates

This section and the next two preserve the original planning assumptions. Provider prices, quotas, eligibility, and billing behavior in those sections require fresh verification. Use the reminder release checks below for the current Render, PostgreSQL, and Resend setup.

| Layer | Selected Service | Cost | Free Tier / Student Benefit Limits | Why This Wins Over Alternatives |
| :--- | :--- | :--- | :--- | :--- |
| **Domain** | **.tech Domain** (via GitHub Student Pack or CodeChef promo) | **$0** (1 yr) | Free 1-year `.tech` registration (disable auto-renew immediately) | Zero DNS cost; professional B2B domain ready for DKIM/SPF email authentication |
| **Frontend Hosting** | **Cloudflare Pages** or **Vercel Hobby** | **$0/mo** | Unlimited bandwidth (Cloudflare Pages) / 100GB (Vercel), automatic SSL, preview deploys | Zero cold starts, instant global CDN, native Next.js/React support |
| **Backend & Cron Worker** | **Render web service + independent scheduled runner** | Web service can be free | Render Free sleeps after 15 idle minutes. Render Cron starts at $1/month. | The web service can serve the demo. An independent runner can process reminders without visits. |
| **PostgreSQL Database** | **Neon.tech** or **Supabase** | **$0/mo** | Neon: 0.5 GB storage, 190 compute hours/mo, branching; Supabase: 500 MB storage, unlimited API requests | Full standard PostgreSQL 16 supporting `FOR UPDATE SKIP LOCKED` and ACID transactions |
| **Transactional Email** | **Resend** | **$0/mo** | 100 emails/day, 3,000/month, up to three verified domains | Supports a branded sender and separate Reply-To |
| **SaaS Billing & Taxes (MoR)** | **Dodo Payments** or **Lemon Squeezy** | **$0/mo** (pay-per-sale fee only) | May handle tax collection as Merchant of Record; check current terms and regional eligibility | Can reduce upfront billing and tax administration for small businesses selling globally; verify supported payment methods and local compliance |
| **Error Monitoring & Uptime** | **BetterStack / UptimeRobot** | **$0/mo** | 5-minute HTTP `/healthz` checks + instant email/Telegram downtime alerts | Guarantees you know immediately if the worker or DB drops |

---

## 2. Historical student-pack candidates

The original plan considered these offers. Check current terms and account eligibility before relying on them.
1. **Free `.tech` Domain (1 Year):** Claim via the `.tech` partner offer in the Student Pack (or use an existing claimed `.tech` domain). Immediately turn off auto-renewal in the registrar dashboard so no card charge ever triggers.
2. **DigitalOcean ($200 Credit for 1 Year):** Optional backup host—if a dedicated $4–$6/mo Linux Droplet + managed cron worker is needed, an eligible $200 student credit could offset hosting costs for a year.
3. **Namecheap / .me / .live Domains:** Backup domains if you want separate staging vs. production domains.
4. **MongoDB / Heroku / Azure Credits:** Use eligible Azure student/lab credits only if needed; **Neon + Koyeb + Cloudflare Pages** requires zero credit card and avoids accidental billing burn.

---

## 3. Historical deployment proposal

The Koyeb topology and checkout links below were proposals. The current checklist covers the Render worker. Verify that checkout, entitlement changes, and cancellation work before publishing any pricing links.
1. **Frontend (`app.yourdomain.tech`):** Deployed on **Cloudflare Pages** (Next.js static/edge build).
2. **Go API + Worker (`api.yourdomain.tech`):** Single compiled Go binary deployed on **Koyeb Free Tier** (or DigitalOcean $4 Droplet using Student Pack $200 credit). Runs HTTP server + internal 15-minute `robfig/cron` ticker in one process.
3. **Database:** **Neon.tech** PostgreSQL instance in Singapore (`ap-southeast-1`) or Mumbai (`ap-south-1`) for low latency.
4. **Email authentication:** Publish the SPF and DKIM records Resend provides and configure a DMARC policy for the sending domain. Check the headers and inbox placement with a test recipient you control.
5. **Checkout Links (`yourdomain.tech/pricing`):** Embed **Dodo Payments** or **Lemon Squeezy** checkout links for the **$19/mo Pro Plan** and **$69 Lifetime Deal**, wired to `/webhooks/billing` to upgrade `users.plan_tier` automatically on purchase.

---

## 4. Cost guardrails
- Confirm account quotas, overage settings, and any credit expiry before adding a service. Get approval before provisioning a paid service.
- **Application sending budget:** Workers sharing one database reserve at most 90 reminder send attempts per UTC day. Failed or uncertain provider calls and retries each use a slot. When the budget fills, unsent reminders stay queued for the next day's runs. Resend enforces its separate account-wide daily and monthly quotas, which also cover activity outside this database.
- **Database Storage Hygiene:** Auto-delete raw uploaded CSV/PDF files immediately after parsing invoice rows into PostgreSQL so database size stays well under `50 MB` (10% of the `500 MB` free limit).

## Reminder release checks

- Verify a sender domain you control in Resend. Add the SPF and DKIM records Resend provides at your DNS host and wait for Resend to verify them. Set `RESEND_FROM_EMAIL` to `Invoice Chaser <reminders@YOUR_VERIFIED_DOMAIN>` and add a sending API key as `RESEND_API_KEY`. Use an address you control for the invoice owner's Reply-To in the test account.
- Apply `migrations/004_reminder_daily_budget.sql` before deploying the updated worker. Upgrade every runner that shares the database before relying on the cap. Verify concurrent slot reservations against a disposable database before enabling unattended sending.
- Configure `REMINDER_TEST_DATABASE_URL` with a disposable PostgreSQL database that allows schema creation. From `invoice-chaser/backend`, run `go test -count=1 -v ./internal/worker -run '^TestPostgresDailyBudgetConcurrencyAndDeferral$'`. Check for a PASS on the named test. The test creates an isolated schema, applies the schema and budget migrations, checks the final slot and deferral, and removes its test schema. Keep production credentials out of this test.
- Render Free can sleep after 15 minutes without inbound traffic. For an independent scheduled runner, build with `go build -o invoice-chaser-server ./cmd/server` from the backend directory and invoke `./invoice-chaser-server -run-reminders-once` every 15 minutes. Supply `DATABASE_URL` and the two Resend settings to the runner. Set `REMINDER_TICKER_DISABLED=true` on the web service when moving to the independent runner. Render Cron has a $1 monthly minimum and requires approval before provisioning.
- Run the first tests against a disposable database and an inbox you control. Verify the From and Reply-To headers and compare the inbox message with the provider log. Repeat with an invoice marked paid before the run and confirm no reminder is submitted. Verify scheduled execution with zero website traffic.
- The worker checks invoice status before sending. Payment recorded after that check may overlap with a send already in flight. Acceptance by Resend does not confirm inbox delivery. A stale attempt or an ambiguous send error needs operator review in Resend before any manual resend. Explicit rate limiting can retry after 15 minutes, up to three attempts. Resend's free-plan quota is the delivery cap when transactional overages are disabled.
