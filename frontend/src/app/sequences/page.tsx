"use client";

import { AppShell } from "@/app/app-shell";
import { apiFetch, ReminderRule } from "@/lib/api";
import { useAuth } from "@clerk/nextjs";
import { useCallback, useEffect, useState } from "react";

const variables = ["{{client_name}}", "{{invoice_number}}", "{{amount}}", "{{due_date}}", "{{payment_url}}", "{{business_name}}"];

export default function SequencesPage() {
  const { getToken } = useAuth();
  const [rules, setRules] = useState<ReminderRule[]>([]);
  const [busy, setBusy] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [success, setSuccess] = useState("");

  const loadRules = useCallback(async () => {
    setBusy(true);
    setError("");
    try {
      const token = await getToken();
      const response = await apiFetch<{ data: ReminderRule[] }>("/api/rules", token);
      setRules(response.data);
    } catch (loadError) {
      setError(loadError instanceof Error ? loadError.message : "Could not load reminder stages.");
    } finally {
      setBusy(false);
    }
  }, [getToken]);

  useEffect(() => { void loadRules(); }, [loadRules]);

  const updateRule = (step: number, patch: Partial<ReminderRule>) => {
    setRules((current) => current.map((rule) => rule.step === step ? { ...rule, ...patch } : rule));
  };

  const saveRules = async () => {
    setSaving(true);
    setError("");
    setSuccess("");
    try {
      const token = await getToken();
      await apiFetch("/api/rules", token, { method: "PUT", body: JSON.stringify({ rules }) });
      setSuccess("Reminder stages saved. Queued reminders were recalculated.");
    } catch (saveError) {
      setError(saveError instanceof Error ? saveError.message : "Could not save reminder stages.");
    } finally {
      setSaving(false);
    }
  };

  return (
    <AppShell>
      <div className="page-heading">
        <div>
          <h1>Reminder sequence</h1>
          <p>Set the timing and copy used for each invoice follow-up.</p>
        </div>
      </div>
      {busy ? <div className="loading-state"><div className="skeleton" /><div className="skeleton" /></div> : (
        <div className="stack">
          {rules.map((rule) => (
            <section className="panel rule-card" key={rule.step}>
              <div className="rule-header">
                <h2>Stage {rule.step}</h2>
                <label className="muted">
                  <input
                    type="checkbox"
                    checked={rule.is_active}
                    onChange={(event) => updateRule(rule.step, { is_active: event.target.checked })}
                  />{" "}
                  Active
                </label>
              </div>
              <div className="rule-inputs">
                <label className="form-field">
                  <span>Days from due date</span>
                  <input className="field" type="number" value={rule.offset_days}
                    onChange={(event) => updateRule(rule.step, { offset_days: Number(event.target.value) })} />
                </label>
                <label className="form-field">
                  <span>Send hour (UTC)</span>
                  <input className="field" type="number" min="0" max="23" value={rule.send_hour_utc}
                    onChange={(event) => updateRule(rule.step, { send_hour_utc: Number(event.target.value) })} />
                </label>
                <label className="form-field">
                  <span>Subject</span>
                  <input className="field" value={rule.subject_template}
                    onChange={(event) => updateRule(rule.step, { subject_template: event.target.value })} />
                </label>
              </div>
              <label className="form-field" style={{ marginTop: 13 }}>
                <span>Email body</span>
                <textarea className="textarea" value={rule.body_template}
                  onChange={(event) => updateRule(rule.step, { body_template: event.target.value })} />
              </label>
            </section>
          ))}
          {!rules.length && <div className="empty-state panel"><p>No reminder rules found for your account.</p></div>}
          <p className="muted">Variables: {variables.map((item) => <code key={item} style={{ marginRight: 7 }}>{item}</code>)}</p>
          {error && <p className="inline-message" role="alert">{error}</p>}
          {success && <p className="inline-message success-message" role="status">{success}</p>}
          <div className="page-actions">
            <button className="button button-primary" disabled={saving || rules.length !== 4} onClick={() => void saveRules()}>
              {saving ? "Saving…" : "Save sequence"}
            </button>
          </div>
        </div>
      )}
    </AppShell>
  );
}