"use client";

import { AppShell } from "@/app/app-shell";
import { apiFetch } from "@/lib/api";
import { useAuth } from "@clerk/nextjs";
import { ChangeEvent, DragEvent, useState } from "react";

const expectedColumns = [
  "client_name",
  "client_email",
  "invoice_number",
  "amount",
  "currency",
  "due_date",
  "payment_url",
];

export default function ImportPage() {
  const { getToken } = useAuth();
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<string[][]>([]);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const [isError, setIsError] = useState(false);

  const selectFile = async (selected: File | undefined) => {
    setMessage("");
    setIsError(false);
    if (!selected) return;
    if (!selected.name.toLowerCase().endsWith(".csv")) {
      setIsError(true);
      setMessage("Choose a .csv file.");
      return;
    }
    setFile(selected);
    const text = await selected.text();
    const rows = text.split(/\r?\n/).filter(Boolean).slice(0, 6);
    setPreview(rows.map((row) => row.split(",").map((cell) => cell.trim().replace(/^"|"$/g, ""))));
  };

  const onFileChange = (event: ChangeEvent<HTMLInputElement>) => {
    void selectFile(event.target.files?.[0]);
  };

  const onDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    void selectFile(event.dataTransfer.files[0]);
  };

  const upload = async () => {
    if (!file) return;
    setBusy(true);
    setMessage("");
    setIsError(false);
    try {
      const token = await getToken();
      const formData = new FormData();
      formData.append("file", file);
      const result = await apiFetch<{ imported: number; skipped: number; error_count: number }>(
        "/api/invoices/import-csv",
        token,
        { method: "POST", body: formData },
      );
      setMessage(`Imported ${result.imported}, skipped ${result.skipped}, row errors ${result.error_count}.`);
    } catch (uploadError) {
      setIsError(true);
      setMessage(uploadError instanceof Error ? uploadError.message : "The CSV could not be imported.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <AppShell>
      <div className="page-heading">
        <div>
          <h1>Import invoices</h1>
          <p>Upload a CSV with up to 500 invoice rows. Duplicate invoice numbers are skipped.</p>
        </div>
      </div>
      <section className="panel" style={{ padding: 22 }}>
        <div
          className="dropzone"
          onDragOver={(event) => event.preventDefault()}
          onDrop={onDrop}
        >
          <div>
            <strong>Drop a CSV file here</strong>
            <p className="muted" style={{ margin: "8px 0 0" }}>or choose a file from your device</p>
            <input aria-label="Choose CSV file" type="file" accept=".csv,text/csv" onChange={onFileChange} />
          </div>
        </div>

        <div style={{ marginTop: 22 }}>
          <h2 style={{ fontSize: 14 }}>Required columns</h2>
          <p className="muted">{expectedColumns.join(", ")}</p>
          <a
            className="button secondary"
            href={`data:text/csv;charset=utf-8,${encodeURIComponent(expectedColumns.join(",") + "\r\n")}`}
            download="invoice-chaser-template.csv"
          >
            Download CSV template
          </a>
          <p className="muted">Amount is a decimal value (for example 125.50); due_date uses YYYY-MM-DD. Payment URLs must use HTTPS.</p>
        </div>

        {preview.length > 0 && (
          <div style={{ marginTop: 24 }}>
            <h2 style={{ fontSize: 14 }}>File preview</h2>
            <div className="table-wrap">
              <table>
                <tbody>
                  {preview.map((row, rowIndex) => (
                    <tr key={rowIndex}>
                      {row.map((cell, cellIndex) => rowIndex === 0
                        ? <th key={cellIndex}>{cell}</th>
                        : <td key={cellIndex}>{cell}</td>)}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        )}

        {message && <p className={`inline-message ${isError ? "" : "success-message"}`} role="status">{message}</p>}
        <div className="page-actions">
          <button className="button button-primary" disabled={!file || busy} onClick={() => void upload()}>
            {busy ? "Importing…" : "Import invoices"}
          </button>
        </div>
      </section>
    </AppShell>
  );
}

