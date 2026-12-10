export type InvoiceStatus =
  | "PENDING"
  | "OVERDUE"
  | "PAID"
  | "PAUSED"
  | "CANCELLED";

export interface Invoice {
  id: string;
  client_name: string;
  client_email: string;
  invoice_number: string;
  amount_cents: number;
  currency: string;
  due_date: string;
  payment_url: string;
  status: InvoiceStatus;
  paid_at?: string;
  next_reminder_at?: string;
  has_failed_reminder: boolean;
}

export interface DashboardSummary {
  outstanding_cents: number;
  overdue_cents: number;
  recovered_month_cents: number;
  queued_reminders_count: number;
}

export interface ReminderRule {
  id?: string;
  step: number;
  offset_days: number;
  send_hour_utc: number;
  subject_template: string;
  body_template: string;
  is_active: boolean;
}

export interface UserSettings {
  email: string;
  business_name: string;
  reply_to_email: string;
  brand_color: string;
  plan: string;
  workspace_id: string;
  billing_ready: boolean;
  billing_profile: boolean;
  can_checkout: boolean;
}

interface APIError {
  error?: {
    code?: string;
    message?: string;
  };
}

export async function apiFetch<T>(
  path: string,
  token: string | null,
  init: RequestInit = {},
): Promise<T> {
  if (!token) {
    throw new Error("Your session expired. Sign in again to continue.");
  }
  const headers = new Headers(init.headers);
  headers.set("Authorization", `Bearer ${token}`);
  if (!(init.body instanceof FormData) && init.body !== undefined) {
    headers.set("Content-Type", "application/json");
  }
  const response = await fetch(path, {
    ...init,
    headers,
    cache: "no-store",
  });
  if (!response.ok) {
    const body = (await response.json().catch(() => null)) as APIError | null;
    throw new Error(body?.error?.message ?? `Request failed (${response.status}).`);
  }
  return (await response.json()) as T;
}

export function formatMoney(amountCents: number, currency = "USD"): string {
  return new Intl.NumberFormat(undefined, {
    style: "currency",
    currency,
    maximumFractionDigits: 2,
  }).format(amountCents / 100);
}
