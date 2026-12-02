import { useState, useEffect, useRef } from "react";
import { Button } from "./ui/Button";
import { Badge } from "./ui/Badge";
import { Input } from "./ui/Input";
import { Select } from "./ui/Select";
import { useConfirm } from "./ui/confirmContext";
import MigrationImportWizardModal from "./MigrationImportWizardModal";
import {
  updateSettings,
  browseHostDirectories,
  getSystemBackupDownloadUrl,
  restoreSystemBackup,
} from "../services/api";
import {
  APP_THEMES,
  BRAND_PALETTES,
  applyAppearanceToDocument,
  resizeImageToDataUrl,
  type AppThemeId,
  type BrandPaletteId,
} from "../utils/theme";

interface AppSettingsModalProps {
  isOpen?: boolean;
  suspended?: boolean;
  onClose?: () => void;
  settings: Record<string, string>;
  refreshSettings: () => void;
}

const FISCAL_MONTHS = [
  { value: "01", label: "January (Calendar Year)" },
  { value: "02", label: "February" },
  { value: "03", label: "March" },
  { value: "04", label: "April" },
  { value: "05", label: "May" },
  { value: "06", label: "June" },
  { value: "07", label: "July" },
  { value: "08", label: "August" },
  { value: "09", label: "September" },
  { value: "10", label: "October" },
  { value: "11", label: "November" },
  { value: "12", label: "December" },
];

export default function AppSettingsModal({
  isOpen = true,
  settings,
  refreshSettings,
}: AppSettingsModalProps) {
  const { confirm } = useConfirm();
  const hostHome = settings["HostHomePath"] || "/Users/aj";
  const defaultDropboxPath = settings["DefaultDocumentDropboxPath"] || `${hostHome}/Documents/document-data`;
  const currentPath = settings["DocumentDropboxPath"] || defaultDropboxPath;
  const [folderPath, setFolderPath] = useState(currentPath);
  const [isSaving, setIsSaving] = useState(false);
  const [statusMessage, setStatusMessage] = useState<{ type: "success" | "error"; text: string } | null>(null);

  // Host folder browser state
  const [showBrowser, setShowBrowser] = useState(false);
  const [browserPath, setBrowserPath] = useState(hostHome);
  const [browserParent, setBrowserParent] = useState("");
  const [browserDirs, setBrowserDirs] = useState<string[]>([]);
  const [isLoadingDirs, setIsLoadingDirs] = useState(false);

  // Company & Tax profile state
  const [companyNameInput, setCompanyNameInput] = useState(settings["CompanyName"] || "Unnamed Company");
  const [companyDBAInput, setCompanyDBAInput] = useState(settings["CompanyDBA"] || "");
  const [companyEINInput, setCompanyEINInput] = useState(settings["CompanyEIN"] || "");
  const [companyWebsiteInput, setCompanyWebsiteInput] = useState(settings["CompanyWebsite"] || "");
  const [companyEmailInput, setCompanyEmailInput] = useState(settings["CompanyEmail"] || "");
  const [companyPhoneInput, setCompanyPhoneInput] = useState(settings["CompanyPhone"] || "");
  const [companyAddressInput, setCompanyAddressInput] = useState(settings["CompanyAddress"] || "");
  const [companyIcon, setCompanyIcon] = useState(settings["CompanyIcon"] || "");
  const [entityTypeInput, setEntityTypeInput] = useState(settings["EntityType"] || "SOLE_PROP");
  const [taxMethodInput, setTaxMethodInput] = useState(settings["TaxAccountingMethod"] || "CASH");
  const [defaultBasisInput, setDefaultBasisInput] = useState(settings["DefaultAccountingBasis"] || "ACCRUAL");
  const [fiscalYearStartInput, setFiscalYearStartInput] = useState(settings["FiscalYearStart"] || "01");
  const [isUploadingIcon, setIsUploadingIcon] = useState(false);
  const [companySaveStatus, setCompanySaveStatus] = useState<string | null>(null);
  const iconInputRef = useRef<HTMLInputElement>(null);
  const saveTimersRef = useRef<Record<string, number>>({});

  // Appearance & Branding state
  const [selectedTheme, setSelectedTheme] = useState<AppThemeId>(
    (settings["AppTheme"] as AppThemeId) || "obsidian"
  );
  const [selectedPalette, setSelectedPalette] = useState<BrandPaletteId>(
    (settings["BrandPalette"] as BrandPaletteId) || "emerald"
  );
  const [customHexInput, setCustomHexInput] = useState(settings["BrandCustomHex"] || "#10b981");
  const [appearanceStatus, setAppearanceStatus] = useState<string | null>(null);

  const [isRestoring, setIsRestoring] = useState(false);
  const [restoreStatus, setRestoreStatus] = useState<{ type: "success" | "error"; text: string } | null>(null);
  const [showImportWizard, setShowImportWizard] = useState(false);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const handleRestoreFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const confirmed = await confirm({
      title: "Restore System Backup",
      message: `Are you sure you want to restore from "${file.name}"? This will safely merge or update records in the database.`,
      confirmText: "Restore Backup",
      variant: "danger",
    });
    if (!confirmed) {
      if (fileInputRef.current) fileInputRef.current.value = "";
      return;
    }
    setIsRestoring(true);
    setRestoreStatus(null);
    try {
      const result = await restoreSystemBackup(file);
      const txCount = result.restored.transactions ?? 0;
      const expCount = result.restored.expenses ?? 0;
      setRestoreStatus({
        type: "success",
        text: `Backup restored successfully! (${txCount} transactions, ${expCount} expenses processed)`,
      });
      refreshSettings();
      setTimeout(() => setRestoreStatus(null), 6000);
    } catch (err: unknown) {
      const msg = err instanceof Error ? err.message : "Failed to restore backup";
      setRestoreStatus({ type: "error", text: `Restore failed: ${msg}` });
    } finally {
      setIsRestoring(false);
      if (fileInputRef.current) fileInputRef.current.value = "";
    }
  };

  const getNormalizedTarget = (input: string) => {
    let trimmed = input.trim().replace(/\/+$/, "");
    if (!trimmed || trimmed === "." || trimmed === "./document-data" || trimmed === "document-data") {
      return defaultDropboxPath;
    }
    if (trimmed.startsWith("~")) {
      trimmed = trimmed.replace(/^~/, hostHome);
    }
    if (trimmed.startsWith("home/") || trimmed.startsWith("Users/")) {
      trimmed = "/" + trimmed;
    }
    if (trimmed.endsWith("/document-data")) {
      return trimmed;
    }
    return `${trimmed}/document-data`;
  };

  const normalizedTarget = getNormalizedTarget(folderPath);
  const normalizedCurrent = getNormalizedTarget(currentPath);
  const isChanged = normalizedTarget !== normalizedCurrent;

  useEffect(() => {
    if (!isOpen) return;
    let active = true;
    void Promise.resolve().then(() => {
      if (!active) return;
      setFolderPath(settings["DocumentDropboxPath"] || defaultDropboxPath);
      setCompanyNameInput(settings["CompanyName"] || "Unnamed Company");
      setCompanyEmailInput(settings["CompanyEmail"] || "");
      setCompanyPhoneInput(settings["CompanyPhone"] || "");
      setCompanyAddressInput(settings["CompanyAddress"] || "");
      setCompanyIcon(settings["CompanyIcon"] || "");
      setEntityTypeInput(settings["EntityType"] || "SOLE_PROP");
      setTaxMethodInput(settings["TaxAccountingMethod"] || "CASH");
      setDefaultBasisInput(settings["DefaultAccountingBasis"] || "ACCRUAL");
      setFiscalYearStartInput(settings["FiscalYearStart"] || "01");
      setSelectedTheme((settings["AppTheme"] as AppThemeId) || "obsidian");
      setSelectedPalette((settings["BrandPalette"] as BrandPaletteId) || "emerald");
      setCustomHexInput(settings["BrandCustomHex"] || "#10b981");
      setCompanySaveStatus(null);
      setAppearanceStatus(null);
      setStatusMessage(null);
      setShowBrowser(false);
    });
    return () => {
      active = false;
    };
  }, [isOpen, settings, defaultDropboxPath]);

  useEffect(() => {
    const timers = saveTimersRef.current;
    return () => {
      Object.values(timers).forEach((id) => window.clearTimeout(id));
    };
  }, []);

  const saveFieldNow = async (key: string, value: string) => {
    setCompanySaveStatus("Saving...");
    try {
      await updateSettings(key, value);
      setCompanySaveStatus("Saved");
      refreshSettings();
      window.setTimeout(() => {
        setCompanySaveStatus((prev) => (prev === "Saved" ? null : prev));
      }, 2000);
    } catch (err: unknown) {
      setCompanySaveStatus(err instanceof Error ? err.message : "Failed to save");
    }
  };

  const scheduleSaveField = (key: string, value: string) => {
    if (saveTimersRef.current[key]) {
      window.clearTimeout(saveTimersRef.current[key]);
    }
    setCompanySaveStatus("Saving...");
    saveTimersRef.current[key] = window.setTimeout(() => {
      void saveFieldNow(key, value);
    }, 350);
  };

  const handleIconUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    setIsUploadingIcon(true);
    try {
      const dataUrl = await resizeImageToDataUrl(file, 256);
      await updateSettings("CompanyIcon", dataUrl);
      setCompanyIcon(dataUrl);
      setCompanySaveStatus("Company icon updated!");
      refreshSettings();
      setTimeout(() => setCompanySaveStatus(null), 3000);
    } catch (err: unknown) {
      setCompanySaveStatus(err instanceof Error ? err.message : "Failed to upload icon");
    } finally {
      setIsUploadingIcon(false);
      if (iconInputRef.current) iconInputRef.current.value = "";
    }
  };

  const handleRemoveIcon = async () => {
    setIsUploadingIcon(true);
    try {
      await updateSettings("CompanyIcon", "");
      setCompanyIcon("");
      setCompanySaveStatus("Company icon removed.");
      refreshSettings();
      setTimeout(() => setCompanySaveStatus(null), 3000);
    } catch (err: unknown) {
      setCompanySaveStatus(err instanceof Error ? err.message : "Failed to remove icon");
    } finally {
      setIsUploadingIcon(false);
    }
  };

  const handleThemeChange = async (themeId: AppThemeId) => {
    setSelectedTheme(themeId);
    applyAppearanceToDocument({
      ...settings,
      AppTheme: themeId,
      BrandPalette: selectedPalette,
      BrandCustomHex: customHexInput,
    });
    try {
      await updateSettings("AppTheme", themeId);
      setAppearanceStatus("Theme saved.");
      refreshSettings();
      setTimeout(() => setAppearanceStatus(null), 2500);
    } catch (err: unknown) {
      setAppearanceStatus(err instanceof Error ? err.message : "Failed to save theme");
    }
  };

  const handlePaletteChange = async (paletteId: BrandPaletteId, customHex?: string) => {
    const nextHex = customHex ?? customHexInput;
    setSelectedPalette(paletteId);
    if (customHex !== undefined) setCustomHexInput(customHex);
    applyAppearanceToDocument({
      ...settings,
      AppTheme: selectedTheme,
      BrandPalette: paletteId,
      BrandCustomHex: nextHex,
    });
    try {
      await updateSettings("BrandPalette", paletteId);
      if (paletteId === "custom" && /^#[0-9a-fA-F]{6}$/.test(nextHex)) {
        await updateSettings("BrandCustomHex", nextHex);
      }
      setAppearanceStatus("Brand palette saved.");
      refreshSettings();
      setTimeout(() => setAppearanceStatus(null), 2500);
    } catch (err: unknown) {
      setAppearanceStatus(err instanceof Error ? err.message : "Failed to save brand palette");
    }
  };

  const handleOpenBrowser = async (startPath?: string) => {
    const p =
      startPath !== undefined
        ? startPath
        : folderPath.startsWith("/") || folderPath.startsWith("home/") || folderPath.startsWith("Users/")
        ? folderPath.replace(/\/document-data$/, "") || "/"
        : hostHome;
    setShowBrowser(true);
    await navigateBrowser(p);
  };

  const navigateBrowser = async (path: string) => {
    setIsLoadingDirs(true);
    try {
      const res = await browseHostDirectories(path);
      setBrowserPath(res.currentPath);
      setBrowserParent(res.parentPath);
      setBrowserDirs(res.directories || []);
    } catch {
      try {
        const fallback = await browseHostDirectories(hostHome);
        setBrowserPath(fallback.currentPath);
        setBrowserParent(fallback.parentPath);
        setBrowserDirs(fallback.directories || []);
      } catch {
        setBrowserDirs([]);
      }
    } finally {
      setIsLoadingDirs(false);
    }
  };

  const handleSave = async (e?: React.FormEvent) => {
    if (e) e.preventDefault();
    if (!folderPath.trim()) {
      setStatusMessage({ type: "error", text: "Folder path cannot be empty." });
      return;
    }

    setIsSaving(true);
    setStatusMessage(null);

    try {
      await updateSettings("DocumentDropboxPath", folderPath.trim());
      setStatusMessage({
        type: "success",
        text: `Moved document-data to ${normalizedTarget}.`,
      });
      refreshSettings();
    } catch (err: unknown) {
      setStatusMessage({
        type: "error",
        text: err instanceof Error ? err.message : "Failed to update dropbox location.",
      });
    } finally {
      setIsSaving(false);
    }
  };

  const handleResetDefault = () => {
    setFolderPath(defaultDropboxPath);
    setShowBrowser(false);
  };

  if (!isOpen) return null;

  return (
    <div className="w-full max-w-4xl mx-auto py-2 space-y-8 text-xs">
      {/* Page Header */}
      <div className="border-b border-white/[0.08] pb-4">
        <h2 className="text-lg font-semibold text-white tracking-tight">Settings</h2>
        <p className="text-xs text-zinc-400 mt-0.5">
          Company profile, appearance, document storage, and backups.
        </p>
      </div>

      {/* Section 1: Company & Tax Profile */}
      <section className="grid grid-cols-1 md:grid-cols-12 gap-6 pb-8 border-b border-white/[0.08]">
        <div className="md:col-span-4 space-y-1">
          <h3 className="text-sm font-semibold text-white">Company &amp; Tax</h3>
          <p className="text-xs text-zinc-400 leading-relaxed">
            Shown on invoices, financial reports, and tax filings.
          </p>
          {companySaveStatus && (
            <p className="text-xs font-medium text-emerald-400 pt-1">{companySaveStatus}</p>
          )}
        </div>

        <div className="md:col-span-8 space-y-4">
          {/* Company Icon Upload */}
          <div className="flex items-center gap-4 pb-2">
            <div className="w-12 h-12 rounded-xl border border-white/15 brand-icon-badge flex items-center justify-center overflow-hidden shrink-0">
              {companyIcon ? (
                <img src={companyIcon} alt="Company icon" className="w-full h-full object-cover" />
              ) : (
                <span className="text-base font-black">
                  {(companyNameInput || "U").charAt(0).toUpperCase()}
                </span>
              )}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <input
                ref={iconInputRef}
                type="file"
                accept="image/png,image/jpeg,image/webp,image/svg+xml"
                onChange={handleIconUpload}
                className="hidden"
                aria-label="Upload company icon image"
              />
              <Button
                type="button"
                variant="secondary"
                size="sm"
                isLoading={isUploadingIcon}
                onClick={() => iconInputRef.current?.click()}
              >
                {companyIcon ? "Change Icon" : "Upload Icon"}
              </Button>
              {companyIcon && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={isUploadingIcon}
                  onClick={() => void handleRemoveIcon()}
                >
                  Remove
                </Button>
              )}
              <span className="text-[11px] text-zinc-400">PNG, JPG, WebP, or SVG</span>
            </div>
          </div>

          <Input
            id="settings-company-name"
            label="Company Name"
            type="text"
            value={companyNameInput}
            onChange={(e) => {
              const val = e.target.value;
              setCompanyNameInput(val);
              scheduleSaveField("CompanyName", val.trim() || "Unnamed Company");
            }}
            placeholder="e.g. Acme Contracting LLC"
            className="text-xs"
          />

          <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <Input
              id="settings-company-dba"
              label="DBA / Trade Name"
              type="text"
              value={companyDBAInput}
              onChange={(e) => {
                const val = e.target.value;
                setCompanyDBAInput(val);
                scheduleSaveField("CompanyDBA", val.trim());
              }}
              placeholder="Optional DBA"
              className="text-xs"
            />
            <Input
              id="settings-company-ein"
              label="Tax ID / EIN"
              type="text"
              value={companyEINInput}
              onChange={(e) => {
                const val = e.target.value;
                setCompanyEINInput(val);
                scheduleSaveField("CompanyEIN", val.trim());
              }}
              placeholder="XX-XXXXXXX"
              className="text-xs font-mono"
            />
            <Input
              id="settings-company-website"
              label="Website"
              type="url"
              value={companyWebsiteInput}
              onChange={(e) => {
                const val = e.target.value;
                setCompanyWebsiteInput(val);
                scheduleSaveField("CompanyWebsite", val.trim());
              }}
              placeholder="https://example.com"
              className="text-xs"
            />
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <Input
              id="settings-company-email"
              label="Contact Email"
              type="email"
              value={companyEmailInput}
              onChange={(e) => {
                const val = e.target.value;
                setCompanyEmailInput(val);
                scheduleSaveField("CompanyEmail", val.trim());
              }}
              placeholder="billing@company.com"
              className="text-xs"
            />
            <Input
              id="settings-company-phone"
              label="Phone Number"
              type="tel"
              value={companyPhoneInput}
              onChange={(e) => {
                const val = e.target.value;
                setCompanyPhoneInput(val);
                scheduleSaveField("CompanyPhone", val.trim());
              }}
              placeholder="(555) 123-4567"
              className="text-xs"
            />
          </div>

          <Input
            id="settings-company-address"
            label="Business Address"
            type="text"
            value={companyAddressInput}
            onChange={(e) => {
              const val = e.target.value;
              setCompanyAddressInput(val);
              scheduleSaveField("CompanyAddress", val.trim());
            }}
            placeholder="123 Main St, Suite 400, Austin, TX 78701"
            className="text-xs"
          />

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <Select
              id="settings-entity-type"
              label="Entity Classification"
              value={entityTypeInput}
              onChange={(e) => {
                const val = e.target.value;
                setEntityTypeInput(val);
                void saveFieldNow("EntityType", val);
              }}
              className="text-xs"
            >
              <option value="SOLE_PROP">Sole Prop / Single-Member LLC (Schedule C)</option>
              <option value="LLC">LLC (Limited Liability Company)</option>
              <option value="PARTNERSHIP">Partnership / Multi-Member LLC (Form 1065)</option>
              <option value="S_CORP">S-Corporation (Form 1120-S)</option>
              <option value="C_CORP">C-Corporation (Form 1120)</option>
            </Select>
            <Select
              id="settings-tax-method"
              label="Tax Accounting Method"
              value={taxMethodInput}
              onChange={(e) => {
                const val = e.target.value;
                setTaxMethodInput(val);
                void saveFieldNow("TaxAccountingMethod", val);
              }}
              className="text-xs"
            >
              <option value="CASH">Cash Basis (Default)</option>
              <option value="ACCRUAL">Accrual Basis</option>
            </Select>
            <Select
              id="settings-default-basis"
              label="Default Report Basis"
              value={defaultBasisInput}
              onChange={(e) => {
                const val = e.target.value;
                setDefaultBasisInput(val);
                void saveFieldNow("DefaultAccountingBasis", val);
              }}
              className="text-xs"
            >
              <option value="ACCRUAL">Accrual Basis</option>
              <option value="CASH">Cash Basis</option>
            </Select>
            <Select
              id="settings-fiscal-year"
              label="Fiscal Year Start"
              value={fiscalYearStartInput}
              onChange={(e) => {
                const val = e.target.value;
                setFiscalYearStartInput(val);
                void saveFieldNow("FiscalYearStart", val);
              }}
              className="text-xs"
            >
              {FISCAL_MONTHS.map((m) => (
                <option key={m.value} value={m.value}>
                  {m.label}
                </option>
              ))}
            </Select>
          </div>
        </div>
      </section>

      {/* Section 2: Appearance & Branding */}
      <section className="grid grid-cols-1 md:grid-cols-12 gap-6 pb-8 border-b border-white/[0.08]">
        <div className="md:col-span-4 space-y-1">
          <h3 className="text-sm font-semibold text-white">Appearance &amp; Branding</h3>
          <p className="text-xs text-zinc-400 leading-relaxed">
            Customize app theme and accent colors for buttons and active highlights.
          </p>
          {appearanceStatus && (
            <p className="text-xs font-medium text-emerald-400 pt-1">{appearanceStatus}</p>
          )}
        </div>

        <div className="md:col-span-8 space-y-5">
          {/* Themes */}
          <div className="space-y-2">
            <span className="block text-xs font-medium text-zinc-300">App Theme</span>
            <div className="grid grid-cols-1 min-[360px]:grid-cols-2 sm:grid-cols-4 gap-2.5">
              {APP_THEMES.map((theme) => {
                const active = selectedTheme === theme.id;
                return (
                  <button
                    key={theme.id}
                    type="button"
                    onClick={() => void handleThemeChange(theme.id)}
                    aria-pressed={active}
                    className={`p-2.5 rounded-xl border text-left transition-all cursor-pointer ${
                      active
                        ? "brand-active-item ring-1 ring-[var(--brand-primary)]"
                        : "bg-[#0a0c10] border-white/10 hover:border-white/25"
                    }`}
                  >
                    <div className="flex items-center gap-1 mb-2">
                      {theme.swatches.map((hex, i) => (
                        <span
                          key={i}
                          className="w-4 h-4 rounded-md border border-white/15"
                          style={{ backgroundColor: hex }}
                        />
                      ))}
                    </div>
                    <div className="text-xs font-semibold text-white">{theme.name}</div>
                    <div className="text-[11px] text-zinc-400 truncate">{theme.description}</div>
                  </button>
                );
              })}
            </div>
          </div>

          {/* Brand Accent Palettes */}
          <div className="space-y-2">
            <span className="block text-xs font-medium text-zinc-300">
              Brand Accent &amp; Touchpoints
            </span>
            <div className="flex flex-wrap items-center gap-2">
              {BRAND_PALETTES.map((pal) => {
                const active = selectedPalette === pal.id;
                return (
                  <button
                    key={pal.id}
                    type="button"
                    onClick={() => void handlePaletteChange(pal.id)}
                    aria-pressed={active}
                    className={`inline-flex items-center gap-2 px-3 py-1.5 rounded-lg border text-xs font-medium transition-all cursor-pointer ${
                      active
                        ? "bg-white/10 border-white/30 text-white font-semibold"
                        : "bg-[#0a0c10] border-white/10 text-zinc-300 hover:border-white/25 hover:text-white"
                    }`}
                  >
                    <span
                      className="w-3 h-3 rounded-full shrink-0"
                      style={{ backgroundColor: pal.hex }}
                    />
                    <span>{pal.name}</span>
                  </button>
                );
              })}

              <label
                className={`inline-flex items-center gap-2 px-2.5 py-1 rounded-lg border text-xs font-medium transition-all cursor-pointer ${
                  selectedPalette === "custom"
                    ? "bg-white/10 border-white/30 text-white font-semibold"
                    : "bg-[#0a0c10] border-white/10 text-zinc-300 hover:border-white/25"
                }`}
              >
                <input
                  type="color"
                  aria-label="Custom brand color"
                  value={/^#[0-9a-fA-F]{6}$/.test(customHexInput) ? customHexInput : "#10b981"}
                  onChange={(e) => void handlePaletteChange("custom", e.target.value)}
                  className="w-4 h-4 rounded bg-transparent border-0 p-0 cursor-pointer"
                />
                <span>Custom</span>
              </label>
            </div>
          </div>
        </div>
      </section>

      {/* Section 3: Document Storage */}
      <section className="grid grid-cols-1 md:grid-cols-12 gap-6 pb-8 border-b border-white/[0.08]">
        <div className="md:col-span-4 space-y-1.5">
          <div className="flex items-center gap-2">
            <h3 className="text-sm font-semibold text-white">Document Storage</h3>
            <Badge variant="success">Active</Badge>
          </div>
          <p className="text-xs text-zinc-400 leading-relaxed">
            Watched <span className="font-mono text-zinc-300">document-data</span> folder on your computer.
          </p>
        </div>

        <div className="md:col-span-8 space-y-3">
          <form onSubmit={handleSave} className="space-y-3">
            <div className="flex flex-col sm:flex-row items-end gap-2">
              <div className="flex-1 w-full">
                <Input
                  id="settings-dropbox-path"
                  label="Folder Path"
                  type="text"
                  value={folderPath}
                  onChange={(e) => setFolderPath(e.target.value)}
                  placeholder={defaultDropboxPath}
                  className="font-mono text-xs"
                />
              </div>
              <Button
                type="button"
                variant="secondary"
                size="sm"
                onClick={() => {
                  if (showBrowser) {
                    setShowBrowser(false);
                  } else {
                    void handleOpenBrowser();
                  }
                }}
                className="w-full sm:w-auto h-9 px-3 shrink-0"
              >
                {showBrowser ? "Hide Browser" : "Browse..."}
              </Button>
            </div>

            {showBrowser && (
              <div className="rounded-xl border border-white/10 bg-[#0b0d12] overflow-hidden">
                <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 bg-white/[0.03] border-b border-white/10">
                  <div className="flex items-center gap-1.5 min-w-0 flex-wrap">
                    {browserParent && (
                      <button
                        type="button"
                        onClick={() => void handleOpenBrowser(browserParent)}
                        className="px-2 py-0.5 rounded bg-white/5 hover:bg-white/10 text-[11px] text-zinc-200 cursor-pointer shrink-0"
                      >
                        ↑ Up
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => void handleOpenBrowser(hostHome)}
                      className="px-2 py-0.5 rounded bg-white/5 hover:bg-white/10 text-[11px] text-zinc-300 cursor-pointer shrink-0"
                    >
                      Home
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleOpenBrowser(`${hostHome}/Documents`)}
                      className="px-2 py-0.5 rounded bg-white/5 hover:bg-white/10 text-[11px] text-zinc-300 cursor-pointer shrink-0"
                    >
                      Documents
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleOpenBrowser("/")}
                      className="px-2 py-0.5 rounded bg-white/5 hover:bg-white/10 text-[11px] text-zinc-300 cursor-pointer shrink-0 font-mono"
                    >
                      /
                    </button>
                    <span className="font-mono text-[11px] text-zinc-300 truncate ml-1">{browserPath}</span>
                  </div>
                  <Button
                    type="button"
                    variant="primary"
                    size="sm"
                    onClick={() => {
                      setFolderPath(browserPath);
                      setShowBrowser(false);
                    }}
                  >
                    Select This Folder
                  </Button>
                </div>
                <div className="max-h-48 overflow-y-auto divide-y divide-white/5">
                  {isLoadingDirs ? (
                    <div className="p-4 text-center text-zinc-400">Loading folders...</div>
                  ) : browserDirs.length === 0 ? (
                    <div className="p-4 text-center text-zinc-400">No subfolders found.</div>
                  ) : (
                    browserDirs.map((dir) => {
                      const nextPath =
                        browserPath === "/"
                          ? `/${dir}`
                          : `${browserPath.replace(/\/$/, "")}/${dir}`;
                      return (
                        <button
                          key={dir}
                          type="button"
                          onClick={() => void handleOpenBrowser(nextPath)}
                          className="w-full text-left px-3 py-2 hover:bg-white/[0.04] flex items-center justify-between text-xs text-zinc-300 cursor-pointer"
                        >
                          <span className="font-mono truncate">{dir}</span>
                          <span className="text-[10px] text-zinc-400">Open →</span>
                        </button>
                      );
                    })
                  )}
                </div>
              </div>
            )}

            <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
              <button
                type="button"
                onClick={handleResetDefault}
                className="text-[11px] text-zinc-400 hover:text-white underline underline-offset-2 cursor-pointer"
              >
                Reset to Default ({defaultDropboxPath})
              </button>
              <Button
                type="submit"
                variant="primary"
                size="sm"
                glow
                disabled={isSaving || !isChanged}
              >
                {isSaving ? "Moving Folder..." : isChanged ? "Move Folder & Connect" : "Location Connected"}
              </Button>
            </div>
          </form>

          {statusMessage && (
            <div
              role="status"
              className={`p-2.5 rounded-lg border text-xs ${
                statusMessage.type === "error"
                  ? "bg-rose-500/10 border-rose-500/25 text-rose-300"
                  : "bg-emerald-500/10 border-emerald-500/25 text-emerald-300"
              }`}
            >
              {statusMessage.text}
            </div>
          )}
        </div>
      </section>

      {/* Section 4: Backup & Restore */}
      <section className="grid grid-cols-1 md:grid-cols-12 gap-6 pb-4">
        <div className="md:col-span-4 space-y-1">
          <h3 className="text-sm font-semibold text-white">Backup &amp; Restore</h3>
          <p className="text-xs text-zinc-400 leading-relaxed">
            Export or restore a full JSON snapshot of your database.
          </p>
        </div>

        <div className="md:col-span-8 space-y-3">
          <div className="flex flex-wrap items-center gap-2.5">
            <a
              href={getSystemBackupDownloadUrl()}
              download
              className="inline-flex items-center gap-1.5 px-3.5 py-2 rounded-lg bg-emerald-500/15 hover:bg-emerald-500/25 text-emerald-300 border border-emerald-500/30 text-xs font-semibold transition-colors"
            >
              <svg className="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth="2" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4" />
              </svg>
              Download Backup (.json)
            </a>

            <input
              ref={fileInputRef}
              type="file"
              accept=".json,application/json"
              onChange={handleRestoreFile}
              className="hidden"
              aria-label="Restore backup JSON file"
            />
            <Button
              type="button"
              variant="secondary"
              size="sm"
              isLoading={isRestoring}
              onClick={() => fileInputRef.current?.click()}
              className="h-8.5"
            >
              Restore from Backup
            </Button>

            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => setShowImportWizard(true)}
              className="h-8.5"
            >
              Import / Migrate Data (CSV / XLSX)
            </Button>
          </div>

          <MigrationImportWizardModal
            isOpen={showImportWizard}
            onClose={() => setShowImportWizard(false)}
            onImported={refreshSettings}
          />

          {restoreStatus && (
            <div
              role="status"
              className={`p-2.5 rounded-lg border text-xs ${
                restoreStatus.type === "error"
                  ? "bg-rose-500/10 border-rose-500/25 text-rose-300"
                  : "bg-emerald-500/10 border-emerald-500/25 text-emerald-300"
              }`}
            >
              {restoreStatus.text}
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
