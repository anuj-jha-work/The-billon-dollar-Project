"use client";

import { AppShell } from "@/app/app-shell";
import { apiFetch, UserSettings } from "@/lib/api";
import { useAuth } from "@clerk/nextjs";
import { FormEvent, useCallback, useEffect, useState } from "react";

export default function SettingsPage() {
  const { getToken } = useAuth();
  const [settings, setSettings] = useState<UserSettings | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [success, setSuccess] = useState("");
  const [billingBusy, setBillingBusy] = useState(false);
  const [billingError, setBillingError] = useState("");

  const loadSettings = useCallback(async () => {
    setError("");
    setLoading(true);
    try {
      const token = await getToken();
      setSettings(await apiFetch<UserSettings>("/api/settings", token));
    } catch (loadError) {
      setError(loadError instanceof Error ? loadError.message : "Could not load profile settings.");
    } finally {
      setLoading(false);
    }
  }, [getToken]);

  useEffect(() => { void loadSettings(); }, [loadSettings]);

  const save = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!settings) return;
    setSaving(true);
    setError("");
    setSuccess("");
    try {
      const token = await getToken();
      await apiFetch("/api/settings", token, {
        method: "PUT",
        body: JSON.stringify({
          business_name: settings.business_name,
          reply_to_email: settings.reply_to_email,
          brand_color: settings.brand_color,
        }),
      });
      setSuccess("Business profile saved.");
    } catch (saveError) {
      setError(saveError instanceof Error ? saveError.message : "Could not save profile settings.");
    } finally {
      setSaving(false);
    }
  };

  const openBilling = async (destination: "checkout" | "portal") => {
    setBillingBusy(true);
    setBillingError("");
    try {
      const { url } = await apiFetch<{ url: string }>(`/api/billing/${destination}`, await getToken(), { method: "POST" });
      window.location.assign(url);
    } catch (billingFailure) {
      setBillingError(billingFailure instanceof Error ? billingFailure.message : "Could not open Stripe.");
      setBillingBusy(false);
    }
  };

  return (
    <AppShell>
      <div className="page-heading">
        <div>
          <h1>Settings</h1>
          <p>Set the business identity and Reply-To used on invoice follow-ups.</p>
        </div>
      </div>
      {loading ? <div className="loading-state"><div className="skeleton" /></div> : settings && (
        <form className="panel" style={{ maxWidth: 720, padding: 22 }} onSubmit={save}>
          <div className="form-grid">
            <label className="form-field form-field-full">
              <span>Account email</span>
              <input className="field" value={settings.email} readOnly />
            </label>
            <label className="form-field form-field-full">
              <span>Business name</span>
              <input className="field" maxLength={160} value={settings.business_name}
                onChange={(event) => setSettings({ ...settings, business_name: event.target.value })} />
            </label>
            <label className="form-field form-field-full">
              <span>Reply-To email</span>
              <input className="field" type="email" required value={settings.reply_to_email}
                onChange={(event) => setSettings({ ...settings, reply_to_email: event.target.value })} />
              <small className="muted">Client replies will go to this address.</small>
            </label>
            <label className="form-field">
              <span>Brand color</span>
              <input className="field" type="color" value={settings.brand_color}
                onChange={(event) => setSettings({ ...settings, brand_color: event.target.value })} />
            </label>
            <label className="form-field">
              <span>Current plan</span>
              <input className="field" value={settings.plan.replaceAll("_", " ")} readOnly />
            </label>
          </div>
          {error && <p className="inline-message" role="alert">{error}</p>}
          {success && <p className="inline-message success-message" role="status">{success}</p>}
          <div className="page-actions">
            <button className="button button-primary" disabled={saving}>{saving ? "Saving…" : "Save settings"}</button>
          </div>
        </form>
      )}
      {settings && (
        <section className="panel" style={{ maxWidth: 720, padding: 22, marginTop: 16 }}>
          <h2>Stripe invoice import</h2>
          <p className="muted">Set <code>invoice_chaser_workspace_id</code> to this workspace ID in the Stripe invoice metadata before finalizing it.</p>
          <label className="form-field">
            <span>Workspace ID</span>
            <input className="field" readOnly value={settings.workspace_id} />
          </label>
        </section>
      )}
      {settings?.billing_ready && (
        <section className="panel" style={{ maxWidth: 720, padding: 22, marginTop: 16 }}>
          <h2>Subscription</h2>
          <p className="muted">Stripe test mode. Your plan updates after Stripe confirms the subscription.</p>
          {billingError && <p className="inline-message" role="alert">{billingError}</p>}
          <div className="page-actions">
            {settings.can_checkout && (
              <button className="button button-primary" disabled={billingBusy} onClick={() => void openBilling("checkout")}>
                Try Pro checkout
              </button>
            )}
            {settings.billing_profile && (
              <button className="button" disabled={billingBusy} onClick={() => void openBilling("portal")}>
                Manage subscription
              </button>
            )}
            <button className="button" disabled={billingBusy || loading} onClick={() => void loadSettings()}>Refresh plan</button>
          </div>
        </section>
      )}
    </AppShell>
  );
}
