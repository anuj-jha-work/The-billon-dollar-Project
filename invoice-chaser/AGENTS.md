# ENGINEERING GOVERNANCE & EXECUTION RULES (`AGENTS.md` / `GEMINI.md`)

## 1. SOURCE OF TRUTH & CONTEXT HIERARCHY
- Read `@invoice_chaser_blueprint.pdf` (or `.html`) and `@ZERO_COST_STUDENT_STACK.md` before writing code or architecture plans.
- Follow the exact database schemas, API routes, state transitions, and QA acceptance criteria defined in the specification packet.
- Never invent extra features, extra database tables, or unrequested abstractions outside the V1 specification.

---

## 2. AUTONOMY & ZERO-INTERRUPTION RULE
- **Do NOT ask the user basic setup, naming, library, or infrastructure questions.** Resolve all technical ambiguities autonomously using the defaults in `@ZERO_COST_STUDENT_STACK.md` and standard production best practices.
- Only pause to ask the user when external account credentials (API keys, DNS records, webhook secrets) are strictly required to run a live integration test.
- When exploring free hosting, database, or email providers, evaluate limits against `@ZERO_COST_STUDENT_STACK.md`, pick the single best $0 option, document why in 2 lines, and proceed immediately.

---

## 3. ANTI-BLUFF & VERIFICATION PROTOCOL
- **Zero Stubs or Placeholders:** Never leave `// TODO`, `// implement later`, `pass`, dummy mock arrays, or truncated files (`// ... rest of code`). Every file touched must be 100% complete and compilable.
- **Mandatory Terminal Proof:** You are strictly forbidden from reporting a task complete until you have executed the relevant verification command (`go test ./...`, `npm run build`, `npm run lint`, or `psql` migration verification) and confirmed exit status `0`.
- **No Conversational Fluff:** Do not output multi-paragraph explanations, apologies, or recap essays. After verification passes, respond in maximum 4 lines listing:
  1. Files created/modified
  2. Verification command run & exit status
  3. Next concrete step

---

## 4. ANTI-AI SLOP & HUMAN ENGINEERING STANDARDS
The codebase and UI must look like they were built by a seasoned human product engineering team—never like an AI-generated template. Strictly enforce every rule below:

### A. UI & Visual Craft (Zero "AI Template" Clichés)
- **Banned Colors & Gradients:** Never use purple/indigo-to-pink gradients (`bg-gradient-to-r from-indigo-500 via-purple-500 to-pink-500`), glowing neon borders, or dark-mode glassmorphism tropes.
- **Color Palette:** Use an authentic financial-tool palette inspired by Stripe, Linear, and Mercury: crisp off-white canvas (`#FAFAFA`), pure white cards (`#FFFFFF`), `1px solid #E5E7EB` hairline borders, slate ink text (`#111827` primary, `#4B5563` secondary), and a single high-contrast accent (`#0F172A` deep slate or `#059669` emerald for paid/recovered states, `#DC2626` crimson for overdue).
- **Typography:** Use `Inter` or `Plus Jakarta Sans` for UI copy and `JetBrains Mono` / tabular numerals (`tabular-nums`) for all invoice amounts, dates, and invoice IDs so columns align vertically.
- **Banned Marketing Copy:** Never use AI buzzwords (*"Supercharge"*, *"Revolutionize"*, *"Unleash"*, *"Seamless"*, *"AI-powered"*, *"Elevate"*, *"Game-changer"*, *"Next-gen"*). Write direct, plain-English operational copy (*"Send polite payment reminders automatically until the invoice is marked paid."*).
- **No Fake Social Proof:** Never generate fake testimonials, stock avatar grids, or made-up customer logos (*"Trusted by Acme Corp"*). Use a real, interactive product preview or live ROI calculator on the landing page instead.
- **Real Empty & Error States:** Every table and dashboard view must have purposeful empty states with a primary action button, loading skeletons (not generic spinning circles), and specific inline validation messages.

### B. Codebase & Architecture Craft (Senior Team Quality)
- **Domain-Driven Naming:** Name files, packages, and functions after business domain concepts (`invoice_ingestion.go`, `reminder_scheduler.go`, `webhook_verifier.go`), never generic names (`utils.go`, `helpers.ts`, `common.go`).
- **No AI Comment Clutter:** Never write obvious line-by-line narration comments (`// Initialize the database connection`, `// Loop through all invoices`). Only write comments explaining **why** a non-obvious business rule, SQL lock (`FOR UPDATE SKIP LOCKED`), or HMAC edge case exists.
- **Structured Error Handling:** Never swallow errors (`_ = err` or empty `catch (e) {}`). Wrap errors with operational context (`fmt.Errorf("claim due reminders: %w", err)`) and return clean, consistent JSON error envelopes (`{"error": {"code": "...", "message": "..."}}`).
- **Git Hygiene:** Write conventional commits (`feat(worker): add skip-locked reminder dispatcher`, `fix(webhook): enforce constant-time hmac check`). Never include AI co-author trailers in commit messages.

---

## 5. EXECUTION WORKFLOW (PLAN -> DIFF -> VERIFY)
1. **Plan:** Before editing multi-file features, output a concise bullet list of exact file paths to create/modify and edge cases handled.
2. **Execute:** Implement one milestone slice at a time cleanly.
3. **Verify:** Run build, linter, and integration tests against real PostgreSQL before moving to the next milestone.

## Implementation note
Never install or start a local PostgreSQL server when DATABASE_URL points to a hosted database (Neon/Supabase); run SQL against DATABASE_URL or via the Neon SQL editor instead.