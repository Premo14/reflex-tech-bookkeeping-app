import { useCallback, useEffect, useMemo, useState } from "react";
import { Modal } from "./ui/Modal";
import { Button } from "./ui/Button";
import { Input } from "./ui/Input";
import { Select } from "./ui/Select";
import { Badge } from "./ui/Badge";
import {
  commitImport,
  deleteCsvMappingProfile,
  getChartAccounts,
  getCsvMappingProfiles,
  previewImport,
} from "../services/api";
import type {
  ChartAccount,
  CsvMappingProfile,
  MigrationImportCommitResponse,
  MigrationImportKind,
  MigrationImportPreviewResponse,
} from "../types/models";

interface MigrationImportWizardModalProps {
  isOpen: boolean;
  onClose: () => void;
  onImported?: () => void;
}

type WizardTab = "bank" | "coa" | "tb" | "vendors" | "customers";

const TAB_CONFIG: Array<{ id: WizardTab; label: string; endpointKind: MigrationImportKind }> = [
  { id: "bank", label: "Bank Statement", endpointKind: "bank-statement" },
  { id: "coa", label: "Chart of Accounts", endpointKind: "coa" },
  { id: "tb", label: "Opening Trial Balance", endpointKind: "trial-balance" },
  { id: "vendors", label: "Vendors", endpointKind: "counterparties" },
  { id: "customers", label: "Customers", endpointKind: "counterparties" },
];

const FIELD_SPECS: Record<
  WizardTab,
  Array<{ key: string; label: string; required?: boolean }>
> = {
  bank: [
    { key: "dateColumn", label: "Date Column", required: true },
    { key: "descriptionColumn", label: "Description / Payee Column", required: true },
    { key: "amountColumn", label: "Single Amount Column" },
    { key: "debitColumn", label: "Debit Column (if split)" },
    { key: "creditColumn", label: "Credit Column (if split)" },
    { key: "memoColumn", label: "Memo / Notes Column" },
    { key: "fitIdColumn", label: "Reference / FITID Column" },
  ],
  coa: [
    { key: "code", label: "Account Code", required: true },
    { key: "name", label: "Account Name", required: true },
    { key: "type", label: "Account Type", required: true },
    { key: "subType", label: "Sub-Type" },
    { key: "parentCode", label: "Parent Account Code" },
    { key: "description", label: "Description" },
    { key: "scheduleCLine", label: "Schedule C Tax Line" },
  ],
  tb: [
    { key: "accountCode", label: "Account Code", required: true },
    { key: "accountName", label: "Account Name" },
    { key: "debit", label: "Debit Column" },
    { key: "credit", label: "Credit Column" },
    { key: "balance", label: "Single Net Balance Column" },
  ],
  vendors: [
    { key: "name", label: "Vendor Name", required: true },
    { key: "legalName", label: "Legal Name / DBA" },
    { key: "email", label: "Email" },
    { key: "phone", label: "Phone" },
    { key: "address", label: "Address" },
    { key: "defaultTerms", label: "Default Terms" },
    { key: "is1099Eligible", label: "1099 Eligible" },
    { key: "entityClassification", label: "Entity Classification" },
    { key: "w9Status", label: "W-9 Status" },
    { key: "tinLast4", label: "TIN / EIN (Last 4 kept)" },
    { key: "notes", label: "Notes" },
  ],
  customers: [
    { key: "name", label: "Customer Name", required: true },
    { key: "companyName", label: "Company Name" },
    { key: "email", label: "Email" },
    { key: "phone", label: "Phone" },
    { key: "billingAddress", label: "Billing Address" },
    { key: "shippingAddress", label: "Shipping Address" },
    { key: "defaultTerms", label: "Default Terms" },
    { key: "isTaxExempt", label: "Tax Exempt" },
    { key: "taxExemptionNotes", label: "Tax Exemption Notes" },
    { key: "notes", label: "Notes" },
  ],
};

function formatCurrency(val: number | undefined): string {
  const num = typeof val === "number" ? val : 0;
  return new Intl.NumberFormat("en-US", {
    style: "currency",
    currency: "USD",
  }).format(num);
}

export default function MigrationImportWizardModal({
  isOpen,
  onClose,
  onImported,
}: MigrationImportWizardModalProps) {
  const [activeTab, setActiveTab] = useState<WizardTab>("bank");
  const [step, setStep] = useState<1 | 2 | 3>(1);
  const [file, setFile] = useState<File | null>(null);
  const [skipHeaderRows, setSkipHeaderRows] = useState<number>(0);
  const [mapping, setMapping] = useState<Record<string, string>>({});
  const [invertSign, setInvertSign] = useState(false);
  const [dateFormat, setDateFormat] = useState("");
  const [chartAccountId, setChartAccountId] = useState<string>("");
  const [saveProfile, setSaveProfile] = useState(false);
  const [profileName, setProfileName] = useState("");
  const [institution, setInstitution] = useState("");
  const [asOfDate, setAsOfDate] = useState(() => new Date().toISOString().slice(0, 10));
  const [autoPlugTo3090, setAutoPlugTo3090] = useState(false);

  const [accounts, setAccounts] = useState<ChartAccount[]>([]);
  const [profiles, setProfiles] = useState<CsvMappingProfile[]>([]);
  const [preview, setPreview] = useState<MigrationImportPreviewResponse | null>(null);
  const [commitResult, setCommitResult] = useState<MigrationImportCommitResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [errorMsg, setErrorMsg] = useState<string | null>(null);

  const tabMeta = useMemo(
    () => TAB_CONFIG.find((t) => t.id === activeTab) || TAB_CONFIG[0],
    [activeTab]
  );

  const bankAccounts = useMemo(
    () =>
      accounts.filter(
        (a) =>
          a.active &&
          (a.type === "ASSET" || a.subType === "CREDIT_CARD" || a.subType === "LINE_OF_CREDIT")
      ),
    [accounts]
  );

  const refreshReferenceData = useCallback(async () => {
    try {
      const [acctList, profList] = await Promise.all([
        getChartAccounts(),
        getCsvMappingProfiles(),
      ]);
      setAccounts(acctList || []);
      setProfiles(profList || []);
      setChartAccountId((prev) => {
        if (prev) return prev;
        const defChecking = acctList.find((a) => a.code === "1010" && a.active);
        return defChecking ? String(defChecking.id) : "";
      });
    } catch {
      // Non-fatal in modal preloading
    }
  }, []);

  useEffect(() => {
    if (!isOpen) return;
    let cancelled = false;
    Promise.all([getChartAccounts(), getCsvMappingProfiles()])
      .then(([acctList, profList]) => {
        if (cancelled) return;
        setAccounts(acctList || []);
        setProfiles(profList || []);
        setChartAccountId((prev) => {
          if (prev) return prev;
          const defChecking = acctList.find((a) => a.code === "1010" && a.active);
          return defChecking ? String(defChecking.id) : "";
        });
      })
      .catch(() => {
        // Ignore preload failures
      });
    return () => {
      cancelled = true;
    };
  }, [isOpen]);

  const handleTabSwitch = (next: WizardTab) => {
    setActiveTab(next);
    setStep(1);
    setFile(null);
    setPreview(null);
    setCommitResult(null);
    setMapping({});
    setErrorMsg(null);
  };

  const buildFormData = (
    targetFile: File,
    overrideMapping?: Record<string, string>,
    withExtraCommitFields = false
  ): FormData => {
    const fd = new FormData();
    fd.append("file", targetFile);
    const activeMap = overrideMapping ?? mapping;
    const payload: Record<string, unknown> = {
      ...activeMap,
      skipHeaderRows,
    };
    if (activeTab === "bank") {
      payload.invertSign = invertSign;
      if (dateFormat) payload.dateFormat = dateFormat;
      if (chartAccountId) fd.append("chartAccountId", chartAccountId);
    }
    if (activeTab === "vendors" || activeTab === "customers") {
      fd.append("kind", activeTab);
    }
    if (Object.keys(activeMap).length > 0 || skipHeaderRows > 0 || invertSign || dateFormat) {
      fd.append("mappingJson", JSON.stringify(payload));
    }
    if (withExtraCommitFields) {
      if (activeTab === "bank" && saveProfile && profileName.trim()) {
        fd.append("saveProfileName", profileName.trim());
        if (institution.trim()) fd.append("institution", institution.trim());
      }
      if (activeTab === "tb") {
        fd.append("asOfDate", asOfDate);
        fd.append("autoPlugTo3090", autoPlugTo3090 ? "true" : "false");
      }
    }
    return fd;
  };

  const runPreview = async (
    targetFile: File,
    overrideMapping?: Record<string, string>
  ) => {
    setLoading(true);
    setErrorMsg(null);
    try {
      const res = await previewImport(
        tabMeta.endpointKind,
        buildFormData(targetFile, overrideMapping, false)
      );
      setPreview(res);
      if (res.autoMapping) {
        const nextMap: Record<string, string> = {};
        for (const [k, v] of Object.entries(res.autoMapping)) {
          if (typeof v === "string" && v) nextMap[k] = v;
        }
        setMapping(nextMap);
        if (typeof res.autoMapping.invertSign === "boolean") {
          setInvertSign(res.autoMapping.invertSign);
        }
        if (typeof res.autoMapping.dateFormat === "string") {
          setDateFormat(res.autoMapping.dateFormat);
        }
      }
      if (res.matchedProfile?.chartAccountId) {
        setChartAccountId(String(res.matchedProfile.chartAccountId));
      }
      setStep(2);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to preview spreadsheet");
    } finally {
      setLoading(false);
    }
  };

  const handleFileSelected = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const selected = e.target.files?.[0];
    if (!selected) return;
    setFile(selected);
    setCommitResult(null);
    setMapping({});
    await runPreview(selected, {});
  };

  const handleMappingFieldChange = (fieldKey: string, columnHeader: string) => {
    const next = { ...mapping, [fieldKey]: columnHeader };
    setMapping(next);
    if (file) {
      void runPreview(file, next);
    }
  };

  const handleCommit = async () => {
    if (!file) return;
    setLoading(true);
    setErrorMsg(null);
    try {
      const res = await commitImport(
        tabMeta.endpointKind,
        buildFormData(file, mapping, true)
      );
      setCommitResult(res);
      setStep(3);
      await refreshReferenceData();
      onImported?.();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Import commit failed");
    } finally {
      setLoading(false);
    }
  };

  const handleDeleteProfile = async (id: number) => {
    try {
      await deleteCsvMappingProfile(id);
      await refreshReferenceData();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to delete mapping profile");
    }
  };

  const headerOptions = preview?.headers || [];
  const specs = FIELD_SPECS[activeTab];

  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      maxWidth="4xl"
      title={
        <div className="flex items-center gap-2">
          <span>Migration &amp; Spreadsheet Importer</span>
          <Badge variant="info">CSV / XLSX</Badge>
        </div>
      }
    >
      <div className="space-y-5">
        {/* Tabs */}
        <div className="flex flex-wrap gap-1.5 border-b border-white/10 pb-3">
          {TAB_CONFIG.map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => handleTabSwitch(t.id)}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition-colors cursor-pointer ${
                activeTab === t.id
                  ? "bg-emerald-500/20 text-emerald-300 border border-emerald-500/40"
                  : "bg-white/[0.03] text-zinc-400 hover:text-white border border-white/5"
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>

        {/* Step indicator */}
        <div className="flex items-center gap-2 text-xs text-zinc-400">
          <Badge variant={step === 1 ? "success" : "neutral"}>1. Upload File</Badge>
          <span>→</span>
          <Badge variant={step === 2 ? "success" : "neutral"}>2. Map Columns &amp; Validate</Badge>
          <span>→</span>
          <Badge variant={step === 3 ? "success" : "neutral"}>3. Import Summary</Badge>
        </div>

        {errorMsg && (
          <div
            role="alert"
            className="p-3 rounded-lg bg-rose-500/10 border border-rose-500/30 text-xs text-rose-300"
          >
            {errorMsg}
          </div>
        )}

        {/* Step 1: Upload */}
        {step === 1 && (
          <div className="space-y-4">
            <div className="rounded-xl border border-dashed border-white/15 bg-white/[0.02] p-6 text-center space-y-3">
              <p className="text-sm font-medium text-zinc-200">
                Select a <span className="font-mono text-emerald-400">.csv</span> or{" "}
                <span className="font-mono text-emerald-400">.xlsx</span> spreadsheet for{" "}
                {tabMeta.label}
              </p>
              <div className="flex flex-wrap items-center justify-center gap-3">
                <label className="text-xs text-zinc-400 flex items-center gap-2">
                  Skip header preamble rows:
                  <Input
                    type="number"
                    min={0}
                    max={25}
                    value={String(skipHeaderRows)}
                    onChange={(e) => setSkipHeaderRows(Math.max(0, Number(e.target.value) || 0))}
                    className="w-20"
                  />
                </label>
                <label className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-emerald-500 hover:bg-emerald-400 text-black text-xs font-semibold cursor-pointer transition-colors">
                  <span>{loading ? "Reading Spreadsheet..." : "Choose CSV / XLSX File"}</span>
                  <input
                    type="file"
                    accept=".csv,.xlsx"
                    onChange={(e) => void handleFileSelected(e)}
                    className="hidden"
                    disabled={loading}
                  />
                </label>
              </div>
            </div>

            {activeTab === "bank" && profiles.length > 0 && (
              <div className="space-y-2">
                <h4 className="text-xs font-semibold text-zinc-300 uppercase tracking-wider">
                  Saved Bank CSV/XLSX Mapping Profiles
                </h4>
                <div className="divide-y divide-white/5 rounded-xl border border-white/10 bg-white/[0.02]">
                  {profiles.map((p) => (
                    <div key={p.id} className="flex items-center justify-between px-3 py-2 text-xs">
                      <div>
                        <span className="font-medium text-zinc-200">{p.name}</span>
                        {p.institution && (
                          <span className="ml-2 text-zinc-400">({p.institution})</span>
                        )}
                        <div className="text-[11px] text-zinc-500 font-mono">
                          Date: {p.dateColumn} • Desc: {p.descriptionColumn} •{" "}
                          {p.amountColumn || `${p.debitColumn}/${p.creditColumn}`}
                        </div>
                      </div>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => void handleDeleteProfile(p.id)}
                      >
                        Delete
                      </Button>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}

        {/* Step 2: Map & Validate */}
        {step === 2 && preview && (
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="text-xs text-zinc-300">
                File: <span className="font-mono text-white">{file?.name}</span>
                {preview.matchedProfile && (
                  <span className="ml-2">
                    <Badge variant="success">
                      Matched Profile: {preview.matchedProfile.name}
                    </Badge>
                  </span>
                )}
              </div>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => {
                  setStep(1);
                  setPreview(null);
                }}
              >
                Choose Another File
              </Button>
            </div>

            {/* Extra options by tab */}
            {activeTab === "bank" && (
              <div className="grid grid-cols-1 md:grid-cols-3 gap-3 p-3 rounded-xl bg-white/[0.02] border border-white/10">
                <div>
                  <label className="block text-[11px] text-zinc-400 mb-1">
                    Target Bank / Card Account *
                  </label>
                  <Select
                    value={chartAccountId}
                    onChange={(e) => setChartAccountId(e.target.value)}
                  >
                    <option value="">Select account...</option>
                    {bankAccounts.map((a) => (
                      <option key={a.id} value={String(a.id)}>
                        {a.code} — {a.name}
                      </option>
                    ))}
                  </Select>
                </div>
                <div>
                  <label className="block text-[11px] text-zinc-400 mb-1">
                    Date Format Hint
                  </label>
                  <Select
                    value={dateFormat}
                    onChange={(e) => {
                      const nextFmt = e.target.value;
                      setDateFormat(nextFmt);
                    }}
                  >
                    <option value="">Auto-detect</option>
                    <option value="YYYY-MM-DD">YYYY-MM-DD</option>
                    <option value="MM/DD/YYYY">MM/DD/YYYY</option>
                    <option value="DD/MM/YYYY">DD/MM/YYYY</option>
                    <option value="MM-DD-YYYY">MM-DD-YYYY</option>
                  </Select>
                </div>
                <div className="flex items-end pb-1">
                  <label className="flex items-center gap-2 text-xs text-zinc-300 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={invertSign}
                      onChange={(e) => setInvertSign(e.target.checked)}
                    />
                    Invert +/- Sign
                  </label>
                </div>
              </div>
            )}

            {activeTab === "tb" && (
              <div className="grid grid-cols-1 md:grid-cols-2 gap-3 p-3 rounded-xl bg-white/[0.02] border border-white/10">
                <div>
                  <label className="block text-[11px] text-zinc-400 mb-1">
                    Opening Balances As-Of Date *
                  </label>
                  <Input
                    type="date"
                    value={asOfDate}
                    onChange={(e) => setAsOfDate(e.target.value)}
                  />
                </div>
                <div className="flex items-end pb-1">
                  <label className="flex items-center gap-2 text-xs text-zinc-300 cursor-pointer">
                    <input
                      type="checkbox"
                      checked={autoPlugTo3090}
                      onChange={(e) => setAutoPlugTo3090(e.target.checked)}
                    />
                    Auto-plug imbalance to 3090 Opening Balance Equity
                  </label>
                </div>
              </div>
            )}

            {/* Column mapping grid */}
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3">
              {specs.map((f) => (
                <div key={f.key}>
                  <label className="block text-[11px] text-zinc-400 mb-1">
                    {f.label}
                    {f.required ? " *" : ""}
                  </label>
                  <Select
                    value={mapping[f.key] || ""}
                    onChange={(e) => handleMappingFieldChange(f.key, e.target.value)}
                  >
                    <option value="">(Unmapped)</option>
                    {headerOptions.map((h, idx) => (
                      <option key={`${idx}-${h}`} value={h}>
                        {h}
                      </option>
                    ))}
                  </Select>
                </div>
              ))}
            </div>

            {activeTab === "bank" && (
              <div className="p-3 rounded-xl bg-white/[0.02] border border-white/10 space-y-2">
                <label className="flex items-center gap-2 text-xs text-zinc-200 cursor-pointer">
                  <input
                    type="checkbox"
                    checked={saveProfile}
                    onChange={(e) => setSaveProfile(e.target.checked)}
                  />
                  Save mapping profile for future imports
                </label>
                {saveProfile && (
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 pt-1">
                    <Input
                      placeholder="Profile name (e.g. Chase Checking CSV)"
                      value={profileName}
                      onChange={(e) => setProfileName(e.target.value)}
                    />
                    <Input
                      placeholder="Institution (optional)"
                      value={institution}
                      onChange={(e) => setInstitution(e.target.value)}
                    />
                  </div>
                )}
              </div>
            )}

            {/* Validation summary */}
            <div className="flex flex-wrap items-center gap-3 text-xs">
              {activeTab === "tb" ? (
                <>
                  <Badge variant="neutral">
                    Total DR: {formatCurrency(preview.totalDebit)}
                  </Badge>
                  <Badge variant="neutral">
                    Total CR: {formatCurrency(preview.totalCredit)}
                  </Badge>
                  <Badge variant={preview.isBalanced ? "success" : "warning"}>
                    {preview.isBalanced
                      ? "Balanced ($0.00 diff)"
                      : `Difference: ${formatCurrency(preview.difference)}`}
                  </Badge>
                </>
              ) : (
                <>
                  <Badge variant="success">Valid: {preview.validCount ?? 0}</Badge>
                  {typeof preview.createCount === "number" && (
                    <Badge variant="info">Create: {preview.createCount}</Badge>
                  )}
                  {typeof preview.updateCount === "number" && (
                    <Badge variant="neutral">Update: {preview.updateCount}</Badge>
                  )}
                  {(preview.errorCount ?? 0) > 0 && (
                    <Badge variant="danger">Errors: {preview.errorCount}</Badge>
                  )}
                </>
              )}
              {file && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={() => void runPreview(file, mapping)}
                  disabled={loading}
                >
                  Re-validate Preview
                </Button>
              )}
            </div>

            {preview.errors && preview.errors.length > 0 && (
              <div className="max-h-28 overflow-y-auto rounded-lg bg-amber-500/10 border border-amber-500/25 p-2.5 text-[11px] text-amber-200 space-y-0.5">
                {preview.errors.slice(0, 12).map((e, i) => (
                  <div key={i}>{e}</div>
                ))}
              </div>
            )}

            {/* Live preview table */}
            <div className="max-h-56 overflow-auto rounded-xl border border-white/10">
              <table className="w-full text-left text-xs">
                <thead className="bg-white/[0.04] text-zinc-400 sticky top-0">
                  <tr>
                    <th className="px-2.5 py-2">Row</th>
                    {activeTab === "bank" && (
                      <>
                        <th className="px-2.5 py-2">Date</th>
                        <th className="px-2.5 py-2">Description</th>
                        <th className="px-2.5 py-2 text-right">Amount</th>
                        <th className="px-2.5 py-2">Status</th>
                      </>
                    )}
                    {activeTab === "coa" && (
                      <>
                        <th className="px-2.5 py-2">Code</th>
                        <th className="px-2.5 py-2">Name</th>
                        <th className="px-2.5 py-2">Type / SubType</th>
                        <th className="px-2.5 py-2">Action</th>
                      </>
                    )}
                    {activeTab === "tb" && (
                      <>
                        <th className="px-2.5 py-2">Code</th>
                        <th className="px-2.5 py-2">Account</th>
                        <th className="px-2.5 py-2 text-right">Debit</th>
                        <th className="px-2.5 py-2 text-right">Credit</th>
                        <th className="px-2.5 py-2">Status</th>
                      </>
                    )}
                    {(activeTab === "vendors" || activeTab === "customers") && (
                      <>
                        <th className="px-2.5 py-2">Name</th>
                        <th className="px-2.5 py-2">Email</th>
                        <th className="px-2.5 py-2">Terms</th>
                        <th className="px-2.5 py-2">Action</th>
                      </>
                    )}
                  </tr>
                </thead>
                <tbody className="divide-y divide-white/5">
                  {activeTab === "bank" &&
                    (preview.mappedRows || []).map((r) => (
                      <tr key={r.rowNumber}>
                        <td className="px-2.5 py-1.5 text-zinc-500">{r.rowNumber}</td>
                        <td className="px-2.5 py-1.5 font-mono">{r.date}</td>
                        <td className="px-2.5 py-1.5">{r.description}</td>
                        <td className="px-2.5 py-1.5 text-right font-mono">
                          {formatCurrency(r.amount)}
                        </td>
                        <td className="px-2.5 py-1.5">
                          <Badge variant={r.valid ? "success" : "danger"}>
                            {r.valid ? "OK" : r.error || "Invalid"}
                          </Badge>
                        </td>
                      </tr>
                    ))}

                  {activeTab !== "bank" &&
                    (preview.rows || []).slice(0, 25).map((row, idx) => (
                      <tr key={idx}>
                        <td className="px-2.5 py-1.5 text-zinc-500">
                          {String(row.rowNumber ?? idx + 1)}
                        </td>
                        {activeTab === "coa" && (
                          <>
                            <td className="px-2.5 py-1.5 font-mono">{String(row.code ?? "")}</td>
                            <td className="px-2.5 py-1.5">{String(row.name ?? "")}</td>
                            <td className="px-2.5 py-1.5">
                              {String(row.type ?? row.rawType ?? "")}
                              {row.subType ? ` / ${String(row.subType)}` : ""}
                            </td>
                            <td className="px-2.5 py-1.5">
                              <Badge
                                variant={
                                  row.action === "error"
                                    ? "danger"
                                    : row.action === "update"
                                      ? "info"
                                      : "success"
                                }
                              >
                                {String(row.error || row.action || "ok")}
                              </Badge>
                            </td>
                          </>
                        )}
                        {activeTab === "tb" && (
                          <>
                            <td className="px-2.5 py-1.5 font-mono">
                              {String(row.accountCode ?? "")}
                            </td>
                            <td className="px-2.5 py-1.5">{String(row.accountName ?? "")}</td>
                            <td className="px-2.5 py-1.5 text-right font-mono">
                              {formatCurrency(Number(row.debit || 0))}
                            </td>
                            <td className="px-2.5 py-1.5 text-right font-mono">
                              {formatCurrency(Number(row.credit || 0))}
                            </td>
                            <td className="px-2.5 py-1.5">
                              <Badge variant={row.resolved && !row.error ? "success" : "danger"}>
                                {row.error ? String(row.error) : "Mapped"}
                              </Badge>
                            </td>
                          </>
                        )}
                        {(activeTab === "vendors" || activeTab === "customers") && (
                          <>
                            <td className="px-2.5 py-1.5">{String(row.name ?? "")}</td>
                            <td className="px-2.5 py-1.5">{String(row.email ?? "")}</td>
                            <td className="px-2.5 py-1.5">{String(row.defaultTerms ?? "")}</td>
                            <td className="px-2.5 py-1.5">
                              <Badge
                                variant={
                                  row.action === "error"
                                    ? "danger"
                                    : row.action === "update"
                                      ? "info"
                                      : "success"
                                }
                              >
                                {String(row.error || row.action || "ok")}
                              </Badge>
                            </td>
                          </>
                        )}
                      </tr>
                    ))}
                </tbody>
              </table>
            </div>

            <div className="flex justify-end gap-2 pt-2">
              <Button type="button" variant="secondary" onClick={onClose}>
                Cancel
              </Button>
              <Button
                type="button"
                variant="primary"
                glow
                isLoading={loading}
                onClick={() => void handleCommit()}
                disabled={
                  (activeTab === "bank" && !chartAccountId) ||
                  (activeTab === "tb" && (!preview.isBalanced && !autoPlugTo3090)) ||
                  ((activeTab === "coa" || activeTab === "tb") && (preview.errors?.length || 0) > 0)
                }
              >
                Commit Import
              </Button>
            </div>
          </div>
        )}

        {/* Step 3: Summary */}
        {step === 3 && commitResult && (
          <div className="space-y-4">
            <div className="p-4 rounded-xl bg-emerald-500/10 border border-emerald-500/30 space-y-2">
              <div className="text-sm font-semibold text-emerald-300">
                Import Completed Successfully
              </div>
              <div className="text-xs text-zinc-200">
                {activeTab === "bank" && (
                  <>
                    Imported <strong>{commitResult.imported ?? 0}</strong> transactions (Skipped{" "}
                    <strong>{commitResult.skippedDuplicates ?? 0}</strong> duplicates).
                  </>
                )}
                {(activeTab === "coa" || activeTab === "vendors" || activeTab === "customers") && (
                  <>
                    Created <strong>{commitResult.created ?? 0}</strong>, Updated{" "}
                    <strong>{commitResult.updated ?? 0}</strong>, Skipped{" "}
                    <strong>{commitResult.skipped ?? 0}</strong>.
                  </>
                )}
                {activeTab === "tb" && (
                  <>
                    Posted Opening Trial Balance Journal Entry{" "}
                    <strong className="font-mono">{commitResult.entryNumber}</strong> with{" "}
                    <strong>{commitResult.lineCount ?? 0}</strong> lines (DR{" "}
                    {formatCurrency(commitResult.totalDebit)} / CR{" "}
                    {formatCurrency(commitResult.totalCredit)}).
                  </>
                )}
              </div>
            </div>
            <div className="flex justify-end gap-2">
              <Button type="button" variant="secondary" onClick={() => handleTabSwitch(activeTab)}>
                Import Another File
              </Button>
              <Button type="button" variant="primary" onClick={onClose}>
                Done
              </Button>
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}
