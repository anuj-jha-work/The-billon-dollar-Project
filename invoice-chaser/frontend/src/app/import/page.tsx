"use client";

import { AppShell } from "@/app/app-shell";
import { apiFetch } from "@/lib/api";
import { useAuth } from "@clerk/nextjs";
import { readCsvPreview } from "@/lib/csv-preview";
import { ChangeEvent, DragEvent, useRef, useState } from "react";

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
  const [rowErrors, setRowErrors] = useState<{ row: number; message: string }[]>([]);
  const selection = useRef(0);

  const selectFile = async (selected: File | undefined) => {
    if (!selected || busy) return;
    const revision = ++selection.current;
    setFile(null);
    setPreview([]);
    setRowErrors([]);
    setMessage("");
    setIsError(false);
    if (!selected.name.toLowerCase().endsWith(".csv")) {
      setIsError(true);
      setMessage("Choose a .csv file.");
      return;
    }
    try {
      if (selected.size >= 2 * 1024 * 1024) throw new Error("Choose a CSV smaller than 2 MB.");
      const rows = readCsvPreview(await selected.text());
      if (revision !== selection.current) return;
      if (rows.length < 2) throw new Error("Add at least one invoice below the CSV header.");
      if (expectedColumns.some((column) => !rows[0].some((cell) => cell.toLowerCase() === column))) {
        throw new Error("The CSV is missing required columns. Use the template below.");
      }
      setPreview(rows);
      setFile(selected);
    } catch (error) {
      if (revision !== selection.current) return;
      setIsError(true);
      setMessage(error instanceof Error ? error.message : "Could not read the CSV.");
    }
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
    setRowErrors([]);
    try {
      const token = await getToken();
      const formData = new FormData();
      formData.append("file", file);
      const result = await apiFetch<{
        imported: number;
        skipped: number;
        error_count: number;
        errors: { row: number; message: string }[];
      }>(
        "/api/invoices/import-csv",
        token,
        { method: "POST", body: formData },
      );
      setMessage(`Imported ${result.imported}, skipped ${result.skipped}, row errors ${result.error_count}.`);
      setIsError(result.error_count > 0);
      setRowErrors(result.errors ?? []);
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
            <input aria-label="Choose CSV file" type="file" accept=".csv,text/csv" disabled={busy} onChange={onFileChange} />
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
            <h2 style={{ fontSize: 14 }}>Preview of {file?.name}</h2>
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
        {rowErrors.length > 0 && (
          <ul className="inline-message">
            {rowErrors.map(({ row, message }) => <li key={row}>Record {row}: {message}</li>)}
          </ul>
        )}
        <div className="page-actions">
          <button className="button button-primary" disabled={!file || busy} onClick={() => void upload()}>
            {busy ? "Importing…" : "Import invoices"}
          </button>
        </div>
      </section>
    </AppShell>
  );
}
