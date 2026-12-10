"use client";

import { AppShell } from "@/app/app-shell";
import { apiFetch, DashboardSummary, formatMoney, Invoice } from "@/lib/api";
import { useAuth } from "@clerk/nextjs";
import Link from "next/link";
import { FormEvent, useCallback, useEffect, useRef, useState } from "react";

const statusLabels = {
  PENDING: "Pending",
  OVERDUE: "Overdue",
  PAID: "Paid",
  PAUSED: "Paused",
  CANCELLED: "Cancelled",
};

const initialForm = {
  client_name: "",
  client_email: "",
  invoice_number: "",
  amount: "",
  currency: "USD",
  due_date: "",
  payment_url: "",
  stripe_invoice_id: "",
  razorpay_id: "",
};

export default function DashboardPage() {
  const { getToken } = useAuth();
  const [summary, setSummary] = useState<DashboardSummary | null>(null);
  const [invoices, setInvoices] = useState<Invoice[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [search, setSearch] = useState("");
  const invoiceDialog = useRef<HTMLDialogElement>(null);
  const [formError, setFormError] = useState("");
  const [form, setForm] = useState(initialForm);
  const [saving, setSaving] = useState(false);

  const loadData = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const token = await getToken();
      const [metrics, result] = await Promise.all([
        apiFetch<DashboardSummary>("/api/dashboard/summary", token),
        apiFetch<{ data: Invoice[] }>("/api/invoices?page_size=100", token),
      ]);
      setSummary(metrics);
      setInvoices(result.data);
    } catch (loadError) {
      setError(loadError instanceof Error ? loadError.message : "Could not load your invoices.");
    } finally {
      setLoading(false);
    }
  }, [getToken]);

  useEffect(() => { void loadData(); }, [loadData]);

  function openInvoiceForm() {
    setFormError("");
    invoiceDialog.current?.showModal();
  }

  const changeStatus = async (invoice: Invoice, status: "PAID" | "PENDING" | "PAUSED") => {
    setError("");
    try {
      const token = await getToken();
      await apiFetch(`/api/invoices/${invoice.id}/status`, token, {
        method: "PATCH",
        body: JSON.stringify({ status }),
      });
      await loadData();
    } catch (statusError) {
      setError(statusError instanceof Error ? statusError.message : "Could not update invoice.");
    }
  };

  const addInvoice = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setSaving(true);
    setFormError("");
    const amount = Number(form.amount);
    if (!Number.isFinite(amount) || amount <= 0) {
      setFormError("Enter an amount greater than zero.");
      setSaving(false);
      return;
    }
    try {
      const token = await getToken();
      await apiFetch("/api/invoices", token, {
        method: "POST",
        body: JSON.stringify({
          client_name: form.client_name,
          client_email: form.client_email,
          invoice_number: form.invoice_number,
          amount_cents: Math.round(amount * 100),
          currency: form.currency.toUpperCase(),
          due_date: form.due_date,
          payment_url: form.payment_url,
          stripe_invoice_id: form.stripe_invoice_id,
          razorpay_id: form.razorpay_id,
        }),
      });
      invoiceDialog.current?.close();
      setForm(initialForm);
      await loadData();
    } catch (saveError) {
      setFormError(saveError instanceof Error ? saveError.message : "Could not save invoice.");
    } finally {
      setSaving(false);
    }
  };

  const visibleInvoices = invoices.filter((invoice) => {
    const matchesStatus = !statusFilter || invoice.status === statusFilter;
    const searchTerm = search.trim().toLowerCase();
    const matchesSearch = !searchTerm ||
      invoice.client_name.toLowerCase().includes(searchTerm) ||
      invoice.invoice_number.toLowerCase().includes(searchTerm);
    return matchesStatus && matchesSearch;
  });

  return (
    <AppShell>
      <div className="page-heading">
        <div>
          <h1>Overview</h1>
          <p>Your outstanding invoices and scheduled follow-ups.</p>
        </div>
        <div className="invoice-heading-actions">
          <Link className="button" href="/import">Import CSV</Link>
          <button className="button button-primary" onClick={openInvoiceForm}>Add invoice</button>
        </div>
      </div>

      {error && <p className="inline-message" role="alert">{error}</p>}

      <section className="metrics-grid" aria-label="Invoice metrics">
        {[
          ["Outstanding", summary ? formatMoney(summary.outstanding_cents) : "—"],
          ["Overdue", summary ? formatMoney(summary.overdue_cents) : "—"],
          ["Recovered this month", summary ? formatMoney(summary.recovered_month_cents) : "—"],
          ["Scheduled follow-ups", summary?.queued_reminders_count ?? "—"],
        ].map(([label, value]) => (
          <article className="metric-card" key={label}>
            <p className="metric-label">{label}</p>
            {loading ? <div className="skeleton" /> : <p className="metric-value">{value}</p>}
          </article>
        ))}
      </section>

      <section className="panel">
        <div className="panel-heading">
          <div>
            <h2>Invoices</h2>
            {!loading && <p className="invoice-count">{visibleInvoices.length} shown</p>}
          </div>
          <div className="filter-row">
            <input
              aria-label="Search invoices"
              className="field search-field"
              placeholder="Search client or invoice"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
            <select
              aria-label="Filter by status"
              className="select"
              value={statusFilter}
              onChange={(event) => setStatusFilter(event.target.value)}
            >
              <option value="">All statuses</option>
              {Object.entries(statusLabels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
            </select>
          </div>
        </div>
        {loading ? (
          <div className="loading-state"><div className="skeleton" /><div className="skeleton" /><div className="skeleton" /></div>
        ) : visibleInvoices.length === 0 ? (
          <div className="empty-state">
            <h3>{invoices.length ? "No invoices match these filters" : "No invoices yet"}</h3>
            <p>{invoices.length ? "Try a different search or status." : "Add an invoice or import a CSV to start scheduling reminders."}</p>
            {invoices.length > 0 ? (
              <button className="button" onClick={() => { setSearch(""); setStatusFilter(""); }}>Clear filters</button>
            ) : (
              <button className="button button-primary" onClick={openInvoiceForm}>Add your first invoice</button>
            )}
          </div>
        ) : (
          <div className="table-wrap">
            <table className="invoice-table" aria-label="Invoices">
              <thead><tr>
                <th>Invoice</th><th>Client</th><th>Amount</th><th>Due date</th><th>Status</th><th>Next reminder</th><th>Actions</th>
              </tr></thead>
              <tbody>
                {visibleInvoices.map((invoice) => (
                  <tr key={invoice.id}>
                    <td className="numeric invoice-reference">{invoice.invoice_number}</td>
                    <td>{invoice.client_name}<br /><span className="muted">{invoice.client_email}</span></td>
                    <td className="numeric invoice-amount">{formatMoney(invoice.amount_cents, invoice.currency.trim())}</td>
                    <td className="numeric"><span className="invoice-mobile-label">Due date</span>{invoice.due_date.slice(0, 10)}</td>
                    <td><span className={`status ${invoice.status === "OVERDUE" ? "status-overdue" : invoice.status === "PAID" ? "status-paid" : ""}`}>{statusLabels[invoice.status]}</span></td>
                    <td>
                      <span className="invoice-mobile-label">Next reminder</span>
                      <div className="numeric">{invoice.next_reminder_at ? new Date(invoice.next_reminder_at).toLocaleString() : "—"}</div>
                      {invoice.has_failed_reminder && (
                        <small>Reminder needs review. Check the email provider before resending.</small>
                      )}
                    </td>
                    <td>
                      <div className="row-actions">
                        {invoice.status !== "PAID" && invoice.status !== "CANCELLED" && (
                          <>
                            <button className="button button-small" onClick={() => void changeStatus(invoice, "PAID")}>Mark paid</button>
                            <button className="button button-small" onClick={() => void changeStatus(invoice, invoice.status === "PAUSED" ? "PENDING" : "PAUSED")}>
                              {invoice.status === "PAUSED" ? "Resume" : "Pause"}
                            </button>
                          </>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <dialog ref={invoiceDialog} className="modal invoice-dialog" aria-labelledby="invoice-dialog-title" onCancel={(event) => {
        if (saving) event.preventDefault();
      }}>
          <form onSubmit={addInvoice}>
            <h2 id="invoice-dialog-title">Add an invoice</h2>
            <p className="muted">Eligible follow-ups use your active reminder sequence.</p>
            {formError && <p className="inline-message" role="alert">{formError}</p>}
            <div className="form-grid">
              {[
                ["Client name", "client_name", "text"],
                ["Client email", "client_email", "email"],
                ["Invoice number", "invoice_number", "text"],
                ["Amount", "amount", "number"],
                ["Currency", "currency", "text"],
                ["Due date", "due_date", "date"],
                ["Secure payment URL", "payment_url", "url"],
                ["Stripe invoice ID (optional)", "stripe_invoice_id", "text"],
                ["Razorpay invoice or link ID (optional)", "razorpay_id", "text"],
              ].map(([label, name, type]) => (
                <label className={`form-field ${name === "payment_url" ? "form-field-full" : ""}`} key={name}>
                  <span>{label}</span>
                  <input
                    className="field"
                    required={name !== "stripe_invoice_id" && name !== "razorpay_id"}
                    type={type}
                    placeholder={name === "stripe_invoice_id" ? "in_..." : name === "razorpay_id" ? "inv_... or plink_..." : undefined}
                    min={name === "amount" ? "0.01" : undefined}
                    step={name === "amount" ? "0.01" : undefined}
                    value={form[name as keyof typeof form]}
                    onChange={(event) => setForm((current) => ({ ...current, [name]: event.target.value }))}
                  />
                </label>
              ))}
            </div>
            <div className="modal-footer">
              <button type="button" className="button" disabled={saving} onClick={() => invoiceDialog.current?.close()}>Cancel</button>
              <button className="button button-primary" disabled={saving}>{saving ? "Saving…" : "Save invoice"}</button>
            </div>
          </form>
      </dialog>
    </AppShell>
  );
}
