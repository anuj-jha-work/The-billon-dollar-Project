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
- Configure `REMINDER_TEST_DATABASE_URL` with a disposable PostgreSQL database that allows schema creation. Never point it at production or fall back to `DATABASE_URL`. From `backend`, run `go test -count=1 -v ./internal/worker -run '^(TestPostgresDailyBudgetConcurrencyAndDeferral|TestPostgresDuplicateClaimsStaleRecoveryAndPaidGuard)$'`. Check for PASS on both tests. They create isolated schemas, apply migrations 001 and 004, verify budget reservation/deferral, duplicate claims, stale recovery, and the paid-before-send guard, then remove their test schemas.
- Render Free can sleep after 15 minutes without inbound traffic and takes about a minute to wake; treat its web service as preview hosting. For an independent runner, build with `go build -trimpath -o invoice-chaser ./cmd/server` from the backend directory and invoke `./invoice-chaser -run-reminders-once` every 15 minutes. Supply `DATABASE_URL`, `RESEND_API_KEY`, and `RESEND_FROM_EMAIL` through the runner's secret/config store. Set `REMINDER_TICKER_DISABLED=true` on the web service when moving to a single external runner.
- Run the first tests against a disposable database and an inbox you control. Verify the From and Reply-To headers and compare the inbox message with the provider log. Repeat with an invoice marked paid before the run and confirm no reminder is submitted. Verify scheduled execution with zero website traffic.
- The worker checks invoice status before sending. Payment recorded after that check may overlap with a send already in flight. Acceptance by Resend does not confirm inbox delivery. A stale attempt or an ambiguous send error needs operator review in Resend before any manual resend. Explicit rate limiting can retry after 15 minutes, up to three attempts. Resend's free-plan quota is the delivery cap when transactional overages are disabled.

## Razorpay payment reminders

- Create the invoice or payment link in Razorpay and enter its `inv_…` or `plink_…` ID when adding the matching invoice to Invoice Chaser. Link one provider reference per invoice.
- For an operator-managed Razorpay account, configure the same webhook secret in Razorpay and the Go service's `RAZORPAY_WEBHOOK_SECRET`. Point the webhook at the Go service's `POST /webhooks/razorpay` and subscribe to `invoice.paid` and `payment_link.paid`. Apply migration 003 before enabling the endpoint.
- Use Razorpay Test mode and a staging database to check the first event. A full payment marks the linked invoice paid and cancels queued reminders. Partial payments leave the reminder sequence active. Repeat the event and confirm that the payment time and cancellation state are unchanged.

## Stripe invoice import and sandbox subscriptions

- In Settings, copy your workspace ID. In the Stripe Dashboard, create a manual-send invoice with an email, a due date, and a positive amount. Before finalizing it, set its `invoice_chaser_workspace_id` metadata to that ID. Automatic import supports AUD, CAD, EUR, GBP, INR, NZD, SGD, and USD. The same invoice and a replayed event produce one record.
- Point your Stripe event destination at the Go service's `/webhooks/stripe` route. For invoice import, subscribe to `invoice.finalized` and `invoice.paid`. Keep the live destination secret in `STRIPE_WEBHOOK_SECRET`. If you also use a separate sandbox destination, set its secret as `STRIPE_TEST_WEBHOOK_SECRET`. A single sandbox destination can use the original variable if it is the only destination.
- For sandbox billing, set `STRIPE_API_KEY` to a Stripe test key and `STRIPE_PRO_PRICE_ID` to the sandbox Pro monthly price. Enable the sandbox Billing Portal and subscribe the sandbox destination to `customer.subscription.created`, `updated`, `deleted`, `paused`, and `resumed`. Checkout in this build accepts sandbox keys only.
- Use a disposable workspace and an address you control. Finalize the tagged test invoice, confirm its scheduled reminders, then mark it paid in Stripe test mode. In Settings, open Pro checkout, complete it in the Stripe sandbox, and refresh the plan. Cancel in the sandbox and confirm the plan and reminder eligibility change back.
- The existing free API service now runs the numbered migrations at startup under an advisory lock. From the repository root, the local equivalent is `./backend/invoice-chaser -migrate` after building the executable. Keep migrations and app code on the same commit.

## Current operational handoff (checked 2026-12-04)

### Sender setup
- Add a domain you control in Resend, then publish the exact DNS record names, types, and values Resend displays for that domain. Do not copy generic record values from this document. Merge the Resend SPF include into an existing SPF record rather than publishing a second SPF record. Configure DMARC with the domain owner's chosen policy.
- After Resend shows the domain as verified, set `RESEND_FROM_EMAIL` to `Invoice Chaser <reminders@YOUR_VERIFIED_DOMAIN>` and `RESEND_API_KEY` in the runner's secret store. The one-shot command rejects `@resend.dev`. Set the invoice owner's Reply-To through app settings.
- Test only with a disposable invoice and an inbox you control. Run one reminder, verify the `From` and `Reply-To` headers, and check both the Resend event and the inbox. Repeat with an invoice marked paid before the run; confirm no provider send. A provider acceptance or `Delivered` event is not an inbox-placement guarantee.

### Scheduler choice and verified limits
- This repository is public. GitHub documents standard GitHub-hosted Actions usage as free for public repositories. A scheduled workflow can run on a 15-minute cadence from the default branch. GitHub warns scheduled runs can be delayed or dropped under load, and public-repository schedules are disabled after 60 days without repository activity. Treat this as a $0 best-effort pilot option, not a punctuality SLA. The job must use the existing PostgreSQL claim/guard logic and have a concurrency policy that prevents overlapping runs.
- No scheduled workflow is configured or enabled in this repository. Do not enable one until the database and inbox checks pass and the owner approves it.
- If best-effort scheduling is not acceptable, Render Cron has a $1/month minimum per job and bills for active runtime. Do not provision it without approval.
- Current published Resend Free limits are 100 transactional emails/day and 3,000/month, counting inbound and outbound email, with up to 3 verified domains. The app's separate 90-attempt UTC-day cap also counts retries and uncertain attempts.
- Current published Neon Free limits are 100 CU-hours and 1 GB storage per project per month; compute scales to zero after 5 minutes idle. Confirm the account's live quotas before relying on them.
- Sources: [GitHub schedule event](https://docs.github.com/actions/using-workflows/events-that-trigger-workflows), [GitHub Actions billing](https://docs.github.com/en/billing/concepts/product-billing/github-actions), [GitHub workflow syntax](https://docs.github.com/actions/reference/workflow-syntax-for-github-actions), [Render Free services](https://render.com/docs/free), [Render Cron jobs](https://render.com/docs/cronjobs), [Resend quotas](https://resend.com/docs/knowledge-base/account-quotas-and-limits), [Neon Free plan limits](https://neon.com/faqs/free-plan-limits-and-quotas).

### Migration and no-traffic proof order
1. On a fresh disposable database, apply migrations 001, 002, 003, and 004 in order. On an existing staging database, verify migrations 001–003 are present, run the PostgreSQL integration tests above and the full Go suite, then apply migration 004 before deploying any worker that reserves the daily budget.
2. Verify the sender domain and secrets in the test runner. Build the binary and invoke `-run-reminders-once` from the scheduled runner while the website receives no traffic.
3. Use a due test invoice and an inbox you control. Verify the Actions/job run completes, the reminder changes to `SENT` with a provider message ID, and the provider records the send. Run a second interval to confirm no duplicate. Mark another test invoice paid before a run and confirm no send.
4. Only after staging passes and with explicit approval: back up production, apply migration 004, deploy the compatible backend, configure the verified sender, disable the Render web-service ticker if using an external runner, and enable exactly one scheduler. Never run the PostgreSQL integration test against production.
