import { useState } from "react";
import type { VendorSpendItem } from "../../types/models";
import { createVendor, updateVendor, uploadVendorW9 } from "../../services/api";
import { formatCurrency } from "../../utils/formatCurrency";
import { Badge } from "../ui/Badge";
import { Button } from "../ui/Button";
import { Input } from "../ui/Input";
import { Modal } from "../ui/Modal";
import { Select } from "../ui/Select";

interface VendorTaxQuickFixModalProps {
  vendor: VendorSpendItem | null;
  onClose: () => void;
  onSaved: () => void;
}

const W9_OPTIONS = [
  { value: "MISSING", label: "Missing (Not Collected)" },
  { value: "REQUESTED", label: "Requested from Vendor" },
  { value: "ON_FILE", label: "On File (W-9 Verified)" },
  { value: "EXEMPT", label: "Exempt (Corp / Non-1099)" },
];

const ENTITY_CLASS_OPTIONS = [
  { value: "INDIVIDUAL", label: "Individual / Independent Contractor" },
  { value: "SOLE_PROP", label: "Sole Proprietor" },
  { value: "LLC_SINGLE", label: "Single-Member LLC" },
  { value: "LLC_PARTNERSHIP", label: "Partnership LLC" },
  { value: "PARTNERSHIP", label: "Partnership" },
  { value: "S_CORP", label: "S-Corporation (1099-NEC Exempt)" },
  { value: "C_CORP", label: "C-Corporation (1099-NEC Exempt)" },
  { value: "NONPROFIT", label: "Tax-Exempt / Nonprofit" },
];

export function VendorTaxQuickFixModal({
  vendor,
  onClose,
  onSaved,
}: VendorTaxQuickFixModalProps) {
  if (!vendor) return null;
  return <VendorTaxQuickFixForm key={`${vendor.vendorId || "new"}-${vendor.vendorName}`} vendor={vendor} onClose={onClose} onSaved={onSaved} />;
}

function VendorTaxQuickFixForm({
  vendor,
  onClose,
  onSaved,
}: {
  vendor: VendorSpendItem;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [w9Status, setW9Status] = useState(vendor.w9Status || "MISSING");
  const [entityClassification, setEntityClassification] = useState(
    vendor.entityClassification || "INDIVIDUAL"
  );
  const [tinLast4, setTinLast4] = useState(vendor.tinLast4 || "");
  const [is1099Eligible, setIs1099Eligible] = useState(
    Boolean(vendor.reportable1099Nec ?? vendor.requires1099Nec ?? vendor.requires1099)
  );
  const [w9File, setW9File] = useState<File | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setError(null);
    try {
      const cleanTin4 = tinLast4.replace(/\D/g, "").slice(-4);
      let targetVendorId = vendor.vendorId;
      if (targetVendorId) {
        await updateVendor(targetVendorId, {
          w9Status: w9File ? "ON_FILE" : w9Status,
          entityClassification,
          tinLast4: cleanTin4,
          is1099Eligible,
        });
      } else {
        const created = await createVendor({
          name: vendor.vendorName,
          w9Status: w9File ? "ON_FILE" : w9Status,
          entityClassification,
          tinLast4: cleanTin4,
          is1099Eligible,
          active: true,
        });
        targetVendorId = created.vendor?.id;
      }
      if (w9File && targetVendorId) {
        await uploadVendorW9(targetVendorId, w9File);
      }
      onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save vendor W-9 & tax details");
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      isOpen
      onClose={onClose}
      title={
        <div className="flex items-center gap-2 flex-wrap">
          <span>W-9 &amp; 1099 Compliance — {vendor.vendorName}</span>
          {!vendor.vendorId && (
            <Badge variant="warning" size="sm">
              Not in Vendor Directory yet
            </Badge>
          )}
        </div>
      }
      maxWidth="md"
    >
      <form onSubmit={handleSave} className="space-y-4 text-xs">
        <div className="grid grid-cols-1 min-[380px]:grid-cols-2 gap-2.5 p-3 rounded-xl bg-zinc-950/60 border border-white/10">
          <div>
            <span className="text-[10px] uppercase tracking-wider text-zinc-400 block">Total Spend</span>
            <span className="font-mono font-bold text-white text-sm">{formatCurrency(vendor.totalSpend)}</span>
          </div>
          <div>
            <span className="text-[10px] uppercase tracking-wider text-zinc-400 block">1099-NEC Eligible</span>
            <span className="font-mono font-bold text-amber-300 text-sm">
              {formatCurrency(vendor.nonCardSpend ?? 0)}
            </span>
          </div>
        </div>

        <Select
          id="vendor-tax-w9-status"
          label="W-9 Form Status"
          value={w9Status}
          onChange={(e) => setW9Status(e.target.value)}
        >
          {W9_OPTIONS.map((opt) => (
            <option key={opt.value} value={opt.value}>
              {opt.label}
            </option>
          ))}
        </Select>

        <Select
          id="vendor-tax-entity-class"
          label="Tax Entity Classification"
          value={entityClassification}
          onChange={(e) => {
            const next = e.target.value;
            setEntityClassification(next);
            if ((next === "S_CORP" || next === "C_CORP" || next === "NONPROFIT") && w9Status === "MISSING") {
              setW9Status("EXEMPT");
              setIs1099Eligible(false);
            }
          }}
        >
          {ENTITY_CLASS_OPTIONS.map((opt) => (
            <option key={opt.value} value={opt.value}>
              {opt.label}
            </option>
          ))}
        </Select>

        <Input
          id="vendor-tax-tin-last4"
          label="TIN / EIN Last 4 Digits (Optional)"
          placeholder="e.g. 4821"
          maxLength={4}
          value={tinLast4}
          onChange={(e) => setTinLast4(e.target.value)}
          className="font-mono"
        />

        <div className="space-y-1.5">
          <label htmlFor="vendor-tax-w9-file" className="text-[10px] font-bold text-zinc-400 uppercase tracking-widest pl-1 block">
            Attach W-9 Document (PDF / Image)
          </label>
          <input
            id="vendor-tax-w9-file"
            type="file"
            accept=".pdf,.png,.jpg,.jpeg,.webp"
            onChange={(e) => {
              const f = e.target.files?.[0] || null;
              setW9File(f);
              if (f) setW9Status("ON_FILE");
            }}
            className="w-full text-xs text-zinc-300 file:mr-3 file:py-1.5 file:px-3 file:rounded-lg file:border file:border-white/15 file:bg-white/5 file:text-white hover:file:bg-white/10 cursor-pointer"
          />
          {w9File && <div className="text-[11px] text-emerald-400">Selected: {w9File.name}</div>}
        </div>

        <label className="flex items-center gap-2 text-zinc-200 cursor-pointer pt-1">
          <input
            type="checkbox"
            checked={is1099Eligible}
            onChange={(e) => setIs1099Eligible(e.target.checked)}
            className="rounded border-white/20 bg-zinc-950 text-emerald-500"
          />
          <span>Track as Form 1099-NEC contractor</span>
        </label>

        {error && (
          <div className="p-2.5 rounded-lg bg-rose-500/15 border border-rose-500/30 text-rose-200">
            {error}
          </div>
        )}

        <div className="flex items-center justify-end gap-2 pt-2 border-t border-white/10">
          <Button type="button" variant="secondary" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" variant="primary" size="sm" isLoading={saving}>
            {vendor.vendorId ? "Save Vendor Tax Status" : "Create Vendor & Save"}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
