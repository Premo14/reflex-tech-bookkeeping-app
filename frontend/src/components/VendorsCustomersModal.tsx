import { useState, useEffect, useCallback, useMemo, useRef } from "react";
import { Modal } from "./ui/Modal";
import { Button } from "./ui/Button";
import { Badge } from "./ui/Badge";
import { DataTable, type DataTableColumn, type DataTableSortDirection } from "./ui/DataTable";
import { Input } from "./ui/Input";
import { Select } from "./ui/Select";
import Pagination from "./ui/Pagination";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import { useConfirm } from "./ui/confirmContext";
import type {
  BankTransaction,
  ChartAccount,
  Customer,
  CustomerRetainer,
  Invoice,
  Vendor,
} from "../types/models";
import {
  applyCustomerRetainerToInvoice,
  createCustomer,
  createCustomerRetainer,
  createVendor,
  deleteCustomer,
  deleteVendor,
  getCustomerRetainers,
  getCustomers,
  getInvoices,
  getTransactions,
  getVendors,
  syncCounterpartiesFromHistory,
  updateCustomer,
  updateVendor,
  uploadVendorW9,
  voidCustomerRetainer,
} from "../services/api";
import { formatCurrency } from "../utils/formatCurrency";
import { formatDate, toLocalISODate } from "../utils/dateUtils";

interface VendorsCustomersModalProps {
  isOpen: boolean;
  suspended?: boolean;
  inline?: boolean;
  onClose: () => void;
  accounts: ChartAccount[];
  onUpdated?: () => void;
}

const ITEMS_PER_PAGE = 15;

const inputCls =
  "w-full bg-zinc-950 border border-white/10 rounded-lg px-2.5 py-1.5 text-xs text-white placeholder-zinc-500 focus:outline-none focus:border-emerald-500 transition-colors";
const labelCls =
  "block text-[11px] font-semibold text-zinc-300 mb-1 uppercase tracking-wider";

export default function VendorsCustomersModal({
  isOpen,
  suspended = false,
  inline = false,
  onClose,
  accounts,
  onUpdated,
}: VendorsCustomersModalProps) {
  const { confirm } = useConfirm();

  const [activeTab, setActiveTab] = useState<"vendors" | "customers" | "retainers">("vendors");
  const [vendors, setVendors] = useState<Vendor[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [retainers, setRetainers] = useState<CustomerRetainer[]>([]);
  const [openInvoices, setOpenInvoices] = useState<Invoice[]>([]);
  const [searchQuery, setSearchQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState<"all" | "active" | "archived">("all");
  const [page, setPage] = useState(1);
  const [sortField, setSortField] = useState<string>("name");
  const [sortDir, setSortDir] = useState<DataTableSortDirection>("asc");
  const [showForm, setShowForm] = useState(false);
  const formRef = useRef<HTMLDivElement>(null);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);

  // Vendor form state
  const [editingVendorId, setEditingVendorId] = useState<number | null>(null);
  const [vendorName, setVendorName] = useState("");
  const [vendorEmail, setVendorEmail] = useState("");
  const [vendorPhone, setVendorPhone] = useState("");
  const [vendorAddress, setVendorAddress] = useState("");
  const [vendorTerms, setVendorTerms] = useState("Net 30");
  const [vendorDefaultAccountId, setVendorDefaultAccountId] = useState<string>("");
  const [vendor1099, setVendor1099] = useState(false);
  const [vendorW9, setVendorW9] = useState("MISSING");
  const [vendorTin4, setVendorTin4] = useState("");
  const [vendorClass, setVendorClass] = useState("INDIVIDUAL");
  const [vendorNotes, setVendorNotes] = useState("");
  const [vendorW9Uri, setVendorW9Uri] = useState("");
  const [vendorW9File, setVendorW9File] = useState<File | null>(null);

  // Customer form state
  const [editingCustId, setEditingCustId] = useState<number | null>(null);
  const [custName, setCustName] = useState("");
  const [custCompanyName, setCustCompanyName] = useState("");
  const [custEmail, setCustEmail] = useState("");
  const [custPhone, setCustPhone] = useState("");
  const [custAddress, setCustAddress] = useState("");
  const [custShippingAddress, setCustShippingAddress] = useState("");
  const [custTerms, setCustTerms] = useState("Net 30");
  const [custExempt, setCustExempt] = useState(false);
  const [custExemptNotes, setCustExemptNotes] = useState("");

  // Retainer form state
  const [retCustomerId, setRetCustomerId] = useState<string>("");
  const [retDepositId, setRetDepositId] = useState<string>("");
  const [retDate, setRetDate] = useState(toLocalISODate(new Date()));
  const [retAmount, setRetAmount] = useState("");
  const [retMethod, setRetMethod] = useState("WIRE");
  const [retBankTxId, setRetBankTxId] = useState<string>("");
  const [depositTxs, setDepositTxs] = useState<BankTransaction[]>([]);
  const [retNotes, setRetNotes] = useState("");
  const [applyRetId, setApplyRetId] = useState<number | null>(null);
  const [applyInvId, setApplyInvId] = useState<string>("");
  const [applyAmt, setApplyAmt] = useState<string>("");
  const [applyDate, setApplyDate] = useState(toLocalISODate(new Date()));

  const depositAccounts = useMemo(
    () =>
      accounts.filter(
        (a) =>
          a.active &&
          !a.isControlAccount &&
          (a.subType === "BANK" ||
            a.subType === "SAVINGS" ||
            a.subType === "CASH" ||
            a.code === "1010" ||
            a.code === "1030")
      ),
    [accounts]
  );

  const expenseCategories = useMemo(
    () =>
      accounts.filter(
        (a) => a.active && !a.isControlAccount && (a.type === "EXPENSE" || a.code === "1200")
      ),
    [accounts]
  );

  const loadAll = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const [vRes, cRes, rRes, iRes, txRes] = await Promise.all([
        getVendors(),
        getCustomers(),
        getCustomerRetainers(),
        getInvoices({ status: "SENT" }).catch(() => ({ invoices: [] })),
        typeof getTransactions === "function"
          ? Promise.resolve(getTransactions({ status: "UNLINKED", limit: 50 }))
              .then((r) => r ?? { transactions: [] })
              .catch(() => ({ transactions: [] }))
          : Promise.resolve({ transactions: [] }),
      ]);
      setVendors(vRes.vendors || []);
      setCustomers(cRes.customers || []);
      setRetainers(rRes.retainers || []);
      setOpenInvoices((iRes.invoices || []).filter((inv) => inv.status !== "PAID" && inv.status !== "VOID"));
      setDepositTxs((txRes.transactions || []).filter((tx) => tx.amount > 0));
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load directory");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    if (!isOpen) return;
    const t = setTimeout(() => {
      void loadAll();
    }, 0);
    return () => clearTimeout(t);
  }, [isOpen, loadAll]);

  useEffect(() => {
    if (!retDepositId && depositAccounts.length > 0) {
      const chk = depositAccounts.find((a) => a.code === "1010") || depositAccounts[0];
      const t = setTimeout(() => setRetDepositId(String(chk.id)), 0);
      return () => clearTimeout(t);
    }
  }, [depositAccounts, retDepositId]);

  const handleSyncHistory = async () => {
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      const res = await syncCounterpartiesFromHistory();
      setBanner(`Synced ${res.createdVendors} vendor(s) and ${res.createdCustomers} customer(s) from history.`);
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Sync failed");
    } finally {
      setBusy(false);
    }
  };

  const resetVendorForm = () => {
    setEditingVendorId(null);
    setVendorName("");
    setVendorEmail("");
    setVendorPhone("");
    setVendorAddress("");
    setVendorTerms("Net 30");
    setVendorDefaultAccountId("");
    setVendor1099(false);
    setVendorW9("MISSING");
    setVendorTin4("");
    setVendorClass("INDIVIDUAL");
    setVendorNotes("");
    setVendorW9Uri("");
    setVendorW9File(null);
  };

  const scrollToForm = () => {
    setTimeout(() => {
      formRef.current?.scrollIntoView?.({ behavior: "smooth", block: "nearest" });
    }, 0);
  };

  const handleSaveVendor = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!vendorName.trim()) return;
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      const payload = {
        name: vendorName.trim(),
        email: vendorEmail.trim(),
        phone: vendorPhone.trim(),
        address: vendorAddress.trim(),
        defaultTerms: vendorTerms,
        defaultAccountId: vendorDefaultAccountId ? Number(vendorDefaultAccountId) : undefined,
        is1099Eligible: vendor1099,
        w9Status: vendorW9,
        tinLast4: vendorTin4.trim(),
        entityClassification: vendorClass,
        notes: vendorNotes.trim(),
      };
      let savedVendorId = editingVendorId;
      if (editingVendorId) {
        await updateVendor(editingVendorId, payload);
        setBanner(`Updated vendor “${payload.name}”.`);
      } else {
        const res = await createVendor(payload);
        savedVendorId = res.vendor?.id || null;
        setBanner(`Added vendor “${payload.name}”.`);
      }
      if (vendorW9File && savedVendorId) {
        await uploadVendorW9(savedVendorId, vendorW9File);
      }
      resetVendorForm();
      setShowForm(false);
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save vendor");
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteVendor = async (v: Vendor) => {
    const ok = await confirm({
      title: `Delete vendor “${v.name}”?`,
      message: "Past bills and expenses keep their vendor name, but this vendor will be removed from the directory.",
      confirmText: "Delete",
      cancelText: "Cancel",
      variant: "danger",
    });
    if (!ok) return;

    setBusy(true);
    setError(null);
    try {
      await deleteVendor(v.id);
      if (editingVendorId === v.id) resetVendorForm();
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Cannot delete vendor");
    } finally {
      setBusy(false);
    }
  };

  const resetCustForm = () => {
    setEditingCustId(null);
    setCustName("");
    setCustCompanyName("");
    setCustEmail("");
    setCustPhone("");
    setCustAddress("");
    setCustShippingAddress("");
    setCustTerms("Net 30");
    setCustExempt(false);
    setCustExemptNotes("");
  };

  const handleSaveCustomer = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!custName.trim()) return;
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      const payload = {
        name: custName.trim(),
        companyName: custCompanyName.trim(),
        email: custEmail.trim(),
        phone: custPhone.trim(),
        billingAddress: custAddress.trim(),
        shippingAddress: custShippingAddress.trim(),
        defaultTerms: custTerms,
        isTaxExempt: custExempt,
        taxExemptionNotes: custExemptNotes.trim(),
      };
      if (editingCustId) {
        await updateCustomer(editingCustId, payload);
        setBanner(`Updated customer “${payload.name}”.`);
      } else {
        await createCustomer(payload);
        setBanner(`Added customer “${payload.name}”.`);
      }
      resetCustForm();
      setShowForm(false);
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save customer");
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteCustomer = async (cu: Customer) => {
    const ok = await confirm({
      title: `Delete customer “${cu.name}”?`,
      message: "Existing invoices remain unchanged, but this customer will be removed from the directory.",
      confirmText: "Delete",
      cancelText: "Cancel",
      variant: "danger",
    });
    if (!ok) return;

    setBusy(true);
    setError(null);
    try {
      await deleteCustomer(cu.id);
      if (editingCustId === cu.id) resetCustForm();
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Cannot delete customer");
    } finally {
      setBusy(false);
    }
  };

  const handleCreateRetainer = async (e: React.FormEvent) => {
    e.preventDefault();
    const amt = parseFloat(retAmount);
    if (!retCustomerId || !retDepositId || isNaN(amt) || amt <= 0) {
      setError("Select customer, deposit account, and positive amount.");
      return;
    }
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      await createCustomerRetainer({
        customerId: Number(retCustomerId),
        depositAccountId: Number(retDepositId),
        bankTransactionId: retBankTxId ? Number(retBankTxId) : undefined,
        receivedDate: retDate,
        amount: amt,
        paymentMethod: retMethod,
        notes: retNotes.trim(),
      });
      setRetAmount("");
      setRetBankTxId("");
      setRetNotes("");
      setShowForm(false);
      setBanner("Customer retainer deposit recorded.");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to record retainer");
    } finally {
      setBusy(false);
    }
  };

  const handleApplyRetainer = async (e: React.FormEvent) => {
    e.preventDefault();
    const amt = parseFloat(applyAmt);
    if (!applyRetId || !applyInvId || isNaN(amt) || amt <= 0) return;
    setBusy(true);
    setError(null);
    setBanner(null);
    try {
      await applyCustomerRetainerToInvoice(applyRetId, {
        invoiceId: Number(applyInvId),
        appliedDate: applyDate,
        amount: amt,
      });
      setApplyRetId(null);
      setApplyInvId("");
      setApplyAmt("");
      setBanner("Retainer applied to invoice.");
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to apply retainer");
    } finally {
      setBusy(false);
    }
  };

  const handleVoidRetainer = async (r: CustomerRetainer) => {
    const ok = await confirm({
      title: `Void retainer ${r.retainerNumber}?`,
      message: `This reverses the ${formatCurrency(r.originalAmount)} retainer deposit.`,
      confirmText: "Void Retainer",
      cancelText: "Keep",
      variant: "danger",
    });
    if (!ok) return;

    setBusy(true);
    setError(null);
    try {
      await voidCustomerRetainer(r.id);
      setBanner(`Voided retainer ${r.retainerNumber}.`);
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to void retainer");
    } finally {
      setBusy(false);
    }
  };

  const handleSort = (field: string) => {
    if (sortField === field) {
      setSortDir((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setSortField(field);
      setSortDir(field === "openBalance" || field === "retainerBalance" || field === "remainingAmount" || field === "receivedDate" ? "desc" : "asc");
    }
  };

  const handleToggleVendorActive = async (v: Vendor) => {
    setBusy(true);
    setError(null);
    try {
      await updateVendor(v.id, { active: v.active === false });
      setBanner(v.active === false ? `Restored vendor “${v.name}”.` : `Archived vendor “${v.name}”.`);
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update vendor status");
    } finally {
      setBusy(false);
    }
  };

  const handleToggleCustomerActive = async (cu: Customer) => {
    setBusy(true);
    setError(null);
    try {
      await updateCustomer(cu.id, { active: cu.active === false });
      setBanner(cu.active === false ? `Restored customer “${cu.name}”.` : `Archived customer “${cu.name}”.`);
      await loadAll();
      onUpdated?.();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update customer status");
    } finally {
      setBusy(false);
    }
  };

  const filteredVendors = useMemo(() => {
    const byStatus = vendors.filter((v) => {
      if (statusFilter === "active") return v.active !== false;
      if (statusFilter === "archived") return v.active === false;
      return true;
    });
    const base = !searchQuery.trim()
      ? byStatus
      : byStatus.filter((v) => {
          const q = searchQuery.toLowerCase();
          return (
            v.name.toLowerCase().includes(q) ||
            (v.email && v.email.toLowerCase().includes(q)) ||
            (v.w9Status && v.w9Status.toLowerCase().includes(q))
          );
        });
    return [...base].sort((a, b) => {
      let cmp: number;
      if (sortField === "w9Status") cmp = (a.w9Status || "").localeCompare(b.w9Status || "");
      else if (sortField === "openBalance") cmp = (a.openBalance || 0) - (b.openBalance || 0);
      else cmp = a.name.localeCompare(b.name);
      if (cmp === 0) cmp = a.id - b.id;
      return sortDir === "asc" ? cmp : -cmp;
    });
  }, [vendors, statusFilter, searchQuery, sortField, sortDir]);

  const filteredCustomers = useMemo(() => {
    const byStatus = customers.filter((c) => {
      if (statusFilter === "active") return c.active !== false;
      if (statusFilter === "archived") return c.active === false;
      return true;
    });
    const base = !searchQuery.trim()
      ? byStatus
      : byStatus.filter((c) => {
          const q = searchQuery.toLowerCase();
          return (
            c.name.toLowerCase().includes(q) ||
            (c.companyName && c.companyName.toLowerCase().includes(q)) ||
            (c.email && c.email.toLowerCase().includes(q))
          );
        });
    return [...base].sort((a, b) => {
      let cmp: number;
      if (sortField === "openBalance") cmp = (a.openBalance || 0) - (b.openBalance || 0);
      else if (sortField === "retainerBalance") cmp = (a.retainerBalance || 0) - (b.retainerBalance || 0);
      else cmp = a.name.localeCompare(b.name);
      if (cmp === 0) cmp = a.id - b.id;
      return sortDir === "asc" ? cmp : -cmp;
    });
  }, [customers, statusFilter, searchQuery, sortField, sortDir]);

  const filteredRetainers = useMemo(() => {
    const base = !searchQuery.trim()
      ? retainers
      : retainers.filter((r) => {
          const q = searchQuery.toLowerCase();
          return (
            r.retainerNumber.toLowerCase().includes(q) ||
            (r.customer?.name && r.customer.name.toLowerCase().includes(q)) ||
            String(r.remainingAmount).includes(q.replace(/[$,]/g, ""))
          );
        });
    return [...base].sort((a, b) => {
      let cmp: number;
      if (sortField === "receivedDate") cmp = (new Date(a.receivedDate).getTime() || 0) - (new Date(b.receivedDate).getTime() || 0);
      else if (sortField === "remainingAmount") cmp = a.remainingAmount - b.remainingAmount;
      else cmp = a.retainerNumber.localeCompare(b.retainerNumber);
      if (cmp === 0) cmp = a.id - b.id;
      return sortDir === "asc" ? cmp : -cmp;
    });
  }, [retainers, searchQuery, sortField, sortDir]);

  const activeListLength =
    activeTab === "vendors"
      ? filteredVendors.length
      : activeTab === "customers"
      ? filteredCustomers.length
      : filteredRetainers.length;
  const totalPages = Math.max(1, Math.ceil(activeListLength / ITEMS_PER_PAGE));
  const safePage = Math.min(page, totalPages);
  const pageStart = (safePage - 1) * ITEMS_PER_PAGE;
  const pagedVendors = filteredVendors.slice(pageStart, pageStart + ITEMS_PER_PAGE);
  const pagedCustomers = filteredCustomers.slice(pageStart, pageStart + ITEMS_PER_PAGE);
  const pagedRetainers = filteredRetainers.slice(pageStart, pageStart + ITEMS_PER_PAGE);

  const addActionLabel =
    activeTab === "vendors"
      ? showForm
        ? "Close Form"
        : "+ Add Vendor"
      : activeTab === "customers"
      ? showForm
        ? "Close Form"
        : "+ Add Customer"
      : showForm
      ? "Close Form"
      : "+ Record Retainer";

  return (
    <Modal
      isOpen={isOpen}
      inline={inline}
      hideHeader={inline}
      suspended={suspended}
      onClose={onClose}
      title="Directory"
      maxWidth="5xl"
    >
      <div className="space-y-4 text-xs">
        {/* Top Sub-tabs + Search + Sync + Add */}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-1.5">
            {(["vendors", "customers", "retainers"] as const).map((tab) => (
              <button
                key={tab}
                type="button"
                onClick={() => {
                  setActiveTab(tab);
                  setSearchQuery("");
                  setPage(1);
                  setShowForm(false);
                  setApplyRetId(null);
                  resetVendorForm();
                  resetCustForm();
                }}
                className={`px-3.5 py-1.5 rounded-lg text-xs border transition-colors cursor-pointer ${
                  activeTab === tab
                    ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 font-semibold"
                    : "text-zinc-300 border-white/[0.08] bg-zinc-950/40 hover:text-white hover:bg-white/[0.04] font-medium"
                }`}
              >
                {tab === "vendors"
                  ? `Vendors (${vendors.length})`
                  : tab === "customers"
                  ? `Customers (${customers.length})`
                  : `Retainers (${retainers.length})`}
              </button>
            ))}
          </div>

          <div className="flex items-center gap-2 flex-wrap w-full sm:w-auto">
            {activeTab !== "retainers" && (
              <div className="flex items-center rounded-lg border border-white/10 bg-zinc-950/60 p-0.5">
                {(["all", "active", "archived"] as const).map((st) => (
                  <button
                    key={st}
                    type="button"
                    onClick={() => {
                      setStatusFilter(st);
                      setPage(1);
                    }}
                    className={`px-2 py-1 rounded-md text-[11px] capitalize cursor-pointer transition-colors ${
                      statusFilter === st
                        ? "bg-white/10 text-white font-semibold"
                        : "text-zinc-400 hover:text-white"
                    }`}
                  >
                    {st}
                  </button>
                ))}
              </div>
            )}
            <div className="relative flex-1 min-w-[160px] sm:flex-initial sm:w-48">
              <Input
                type="text"
                aria-label="Search directory"
                placeholder={`Search ${activeTab}...`}
                value={searchQuery}
                onChange={(e) => {
                  setSearchQuery(e.target.value);
                  setPage(1);
                }}
                className="h-8 text-xs pr-7"
                icon={
                  <svg className="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24" aria-hidden="true">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z" />
                  </svg>
                }
              />
              {searchQuery && (
                <button
                  type="button"
                  aria-label="Clear directory search"
                  onClick={() => setSearchQuery("")}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-zinc-400 hover:text-white text-xs cursor-pointer z-10"
                >
                  ✕
                </button>
              )}
            </div>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={handleSyncHistory}
              isLoading={busy}
            >
              Sync from History
            </Button>
            <Button
              type="button"
              variant={showForm ? "secondary" : "primary"}
              size="sm"
              glow={!showForm}
              onClick={() => {
                if (showForm) {
                  setShowForm(false);
                  resetVendorForm();
                  resetCustForm();
                } else {
                  resetVendorForm();
                  resetCustForm();
                  setShowForm(true);
                  scrollToForm();
                }
              }}
            >
              {addActionLabel}
            </Button>
          </div>
        </div>

        {error && (
          <div role="alert" className="p-2.5 rounded-lg bg-red-500/10 border border-red-500/30 text-xs text-red-300">
            {error}
          </div>
        )}
        {banner && (
          <div role="status" className="p-2.5 rounded-lg bg-white/[0.03] border border-white/10 text-xs text-zinc-200 flex items-center gap-2">
            <span className="w-1.5 h-1.5 rounded-full bg-emerald-400 shrink-0" />
            <span>{banner}</span>
          </div>
        )}

        {loading ? (
          <div className="py-12 flex justify-center">
            <LoadingSpinner size="lg" />
          </div>
        ) : activeTab === "vendors" ? (
          <div className="space-y-4">
            {showForm && (
              <div ref={formRef}>
                <form
                  onSubmit={handleSaveVendor}
                  className="bg-[#0a0c10] border border-white/10 rounded-xl p-4 space-y-3"
                >
                  <div className="flex items-center justify-between">
                    <h3 className="text-xs font-semibold text-white">
                      {editingVendorId ? "Edit Vendor" : "Add Vendor"}
                    </h3>
                    <label className="flex items-center gap-2 text-xs text-zinc-300 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={vendor1099}
                        onChange={(e) => setVendor1099(e.target.checked)}
                        className="rounded border-white/20 bg-zinc-950 text-emerald-500"
                      />
                      <span>1099-NEC Eligible Contractor</span>
                    </label>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
                    <div>
                      <label className={labelCls}>Vendor name</label>
                      <input
                        type="text"
                        placeholder="Vendor Name *"
                        value={vendorName}
                        onChange={(e) => setVendorName(e.target.value)}
                        required
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className={labelCls}>Email</label>
                      <input
                        type="email"
                        placeholder="billing@vendor.com"
                        value={vendorEmail}
                        onChange={(e) => setVendorEmail(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className={labelCls}>Phone</label>
                      <input
                        type="tel"
                        placeholder="Optional phone"
                        value={vendorPhone}
                        onChange={(e) => setVendorPhone(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className={labelCls}>Default expense category</label>
                      <Select
                        aria-label="Default Expense Account"
                        value={vendorDefaultAccountId}
                        onChange={(e) => setVendorDefaultAccountId(e.target.value)}
                      >
                        <option value="">Pick per bill</option>
                        {expenseCategories.map((a) => (
                          <option key={a.id} value={a.id}>
                            {a.code} — {a.name}
                          </option>
                        ))}
                      </Select>
                    </div>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3">
                    <div>
                      <label className={labelCls}>Terms</label>
                      <Select
                        aria-label="Vendor Terms"
                        value={vendorTerms}
                        onChange={(e) => setVendorTerms(e.target.value)}
                      >
                        <option value="Due on Receipt">Due on Receipt</option>
                        <option value="Net 15">Net 15</option>
                        <option value="Net 30">Net 30</option>
                        <option value="Net 60">Net 60</option>
                      </Select>
                    </div>
                    <div>
                      <label className={labelCls}>Entity type</label>
                      <Select
                        aria-label="Entity Classification"
                        value={vendorClass}
                        onChange={(e) => setVendorClass(e.target.value)}
                      >
                        <option value="INDIVIDUAL">Individual / Sole Prop</option>
                        <option value="LLC">LLC</option>
                        <option value="S_CORP">S-Corp</option>
                        <option value="C_CORP">C-Corp</option>
                        <option value="PARTNERSHIP">Partnership</option>
                      </Select>
                    </div>
                    <div>
                      <label className={labelCls}>W-9 Status</label>
                      <Select
                        aria-label="W-9 Status"
                        value={vendorW9}
                        onChange={(e) => setVendorW9(e.target.value)}
                      >
                        <option value="MISSING">W-9 Missing</option>
                        <option value="ON_FILE">W-9 On File</option>
                        <option value="EXEMPT">Exempt</option>
                      </Select>
                    </div>
                    <div>
                      <label className={labelCls}>TIN Last 4</label>
                      <input
                        type="text"
                        placeholder="1234"
                        maxLength={4}
                        value={vendorTin4}
                        onChange={(e) => setVendorTin4(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className={labelCls}>Address</label>
                      <input
                        type="text"
                        placeholder="Optional address"
                        value={vendorAddress}
                        onChange={(e) => setVendorAddress(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 items-center pt-1">
                    <div>
                      <label className={labelCls}>W-9 Document (PDF / Image)</label>
                      <div className="flex items-center gap-2">
                        <input
                          type="file"
                          accept=".pdf,.png,.jpg,.jpeg,.webp"
                          onChange={(e) => {
                            const f = e.target.files?.[0] || null;
                            setVendorW9File(f);
                            if (f) setVendorW9("ON_FILE");
                          }}
                          className="w-full text-[11px] text-zinc-300 file:mr-2 file:py-1 file:px-2.5 file:rounded-md file:border file:border-white/15 file:bg-white/5 file:text-white cursor-pointer"
                        />
                        {vendorW9Uri && (
                          <a
                            href={`/api/images/${encodeURIComponent(vendorW9Uri)}`}
                            target="_blank"
                            rel="noreferrer"
                            className="text-[11px] text-emerald-400 hover:underline whitespace-nowrap"
                          >
                            View W-9
                          </a>
                        )}
                      </div>
                    </div>
                  </div>

                  <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-3">
                    <input
                      type="text"
                      placeholder="Notes (optional)"
                      value={vendorNotes}
                      onChange={(e) => setVendorNotes(e.target.value)}
                      className={`${inputCls} flex-1`}
                    />
                    <div className="flex items-center gap-2 shrink-0">
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        onClick={() => {
                          resetVendorForm();
                          setShowForm(false);
                        }}
                      >
                        Cancel
                      </Button>
                      <Button type="submit" variant="primary" size="sm" glow isLoading={busy}>
                        {editingVendorId ? "Update Vendor" : "Save Vendor"}
                      </Button>
                    </div>
                  </div>
                </form>
              </div>
            )}

            <div className="space-y-3">
              <DataTable
                columns={
                  [
                    {
                      key: "name",
                      label: "Vendor",
                      sortable: true,
                      render: (v) => (
                        <>
                          <div className="font-medium text-white flex items-center gap-1.5 flex-wrap">
                            <span>{v.name}</span>
                            {v.active === false && <Badge variant="neutral" size="sm">Archived</Badge>}
                          </div>
                          <div className="text-[11px] text-zinc-400">
                            {v.defaultTerms}
                            {v.email ? ` · ${v.email}` : ""}
                            {v.defaultAccount ? ` · ${v.defaultAccount.code} ${v.defaultAccount.name}` : ""}
                          </div>
                        </>
                      ),
                    },
                    {
                      key: "w9Status",
                      label: "1099 & W-9",
                      sortable: true,
                      render: (v) => (
                        <div className="flex items-center gap-1.5 flex-wrap">
                          {v.is1099Eligible && <Badge variant="warning" size="sm">1099</Badge>}
                          <Badge
                            variant={
                              v.w9Status === "ON_FILE"
                                ? "success"
                                : v.w9Status === "EXEMPT"
                                ? "neutral"
                                : "danger"
                            }
                            size="sm"
                          >
                            {v.w9Status}
                          </Badge>
                        </div>
                      ),
                    },
                    {
                      key: "openBalance",
                      label: "Open Balance",
                      sortable: true,
                      align: "right",
                      cellClassName: "font-mono tabular-nums text-zinc-100 font-semibold whitespace-nowrap",
                      render: (v) => formatCurrency(v.openBalance || 0),
                    },
                    {
                      key: "actions",
                      label: "Actions",
                      align: "right",
                      cellClassName: "whitespace-nowrap space-x-1",
                      render: (v) => (
                        <>
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={() => {
                              setEditingVendorId(v.id);
                              setVendorName(v.name);
                              setVendorEmail(v.email || "");
                              setVendorPhone(v.phone || "");
                              setVendorAddress(v.address || "");
                              setVendorTerms(v.defaultTerms || "Net 30");
                              setVendorDefaultAccountId(
                                v.defaultAccountId ? String(v.defaultAccountId) : ""
                              );
                              setVendor1099(Boolean(v.is1099Eligible));
                              setVendorW9(v.w9Status || "MISSING");
                              setVendorTin4(v.tinLast4 || "");
                              setVendorClass(v.entityClassification || "INDIVIDUAL");
                              setVendorNotes(v.notes || "");
                              setVendorW9Uri(v.w9DocumentUri || "");
                              setVendorW9File(null);
                              setShowForm(true);
                              scrollToForm();
                            }}
                          >
                            Edit
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={() => handleToggleVendorActive(v)}
                          >
                            {v.active === false ? "Restore" : "Archive"}
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={() => handleDeleteVendor(v)}
                            className="hover:text-red-400 hover:bg-red-500/10"
                          >
                            Delete
                          </Button>
                        </>
                      ),
                    },
                  ] satisfies DataTableColumn<Vendor>[]
                }
                data={pagedVendors}
                rowKey={(v) => v.id}
                mobileCardRender={(v) => (
                  <div className="p-3.5 space-y-2 text-xs">
                    <div className="flex items-start justify-between gap-2.5">
                      <div className="min-w-0 flex-1">
                        <div className="font-medium text-white break-words">{v.name}</div>
                        <div className="text-[11px] text-zinc-400 break-words mt-0.5">
                          {v.defaultTerms}
                          {v.email ? ` · ${v.email}` : ""}
                          {v.defaultAccount ? ` · ${v.defaultAccount.code} ${v.defaultAccount.name}` : ""}
                        </div>
                        <div className="flex items-center gap-1.5 flex-wrap mt-1.5">
                          {v.is1099Eligible && <Badge variant="warning" size="sm">1099</Badge>}
                          <Badge
                            variant={
                              v.w9Status === "ON_FILE"
                                ? "success"
                                : v.w9Status === "EXEMPT"
                                ? "neutral"
                                : "danger"
                            }
                            size="sm"
                          >
                            {v.w9Status}
                          </Badge>
                        </div>
                      </div>
                      <div className="text-right shrink-0">
                        <div className="text-[10px] uppercase tracking-wider text-zinc-500">Balance</div>
                        <div className="font-mono tabular-nums text-zinc-100 font-semibold whitespace-nowrap">
                          {formatCurrency(v.openBalance || 0)}
                        </div>
                      </div>
                    </div>
                    <div className="flex justify-end gap-1.5 pt-1 border-t border-white/[0.06]">
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => {
                          setEditingVendorId(v.id);
                          setVendorName(v.name);
                          setVendorEmail(v.email || "");
                          setVendorPhone(v.phone || "");
                          setVendorAddress(v.address || "");
                          setVendorTerms(v.defaultTerms || "Net 30");
                          setVendorDefaultAccountId(
                            v.defaultAccountId ? String(v.defaultAccountId) : ""
                          );
                          setVendor1099(Boolean(v.is1099Eligible));
                          setVendorW9(v.w9Status || "MISSING");
                          setVendorTin4(v.tinLast4 || "");
                          setVendorClass(v.entityClassification || "INDIVIDUAL");
                          setVendorNotes(v.notes || "");
                          setShowForm(true);
                          scrollToForm();
                        }}
                      >
                        Edit
                      </Button>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => handleDeleteVendor(v)}
                        className="hover:text-red-400 hover:bg-red-500/10"
                      >
                        Delete
                      </Button>
                    </div>
                  </div>
                )}
                sortField={sortField}
                sortDirection={sortDir}
                onSort={handleSort}
                emptyState={
                  <div className="p-8 text-center text-zinc-500 rounded-xl border border-white/10 bg-[#0a0c10]">
                    {searchQuery
                      ? `No vendors match “${searchQuery}”.`
                      : "No vendors yet. Click “+ Add Vendor” or “Sync from History”."}
                  </div>
                }
              />
              <Pagination currentPage={safePage} totalPages={totalPages} onPageChange={setPage} />
            </div>
          </div>
        ) : activeTab === "customers" ? (
          <div className="space-y-4">
            {showForm && (
              <div ref={formRef}>
                <form
                  onSubmit={handleSaveCustomer}
                  className="bg-[#0a0c10] border border-white/10 rounded-xl p-4 space-y-3"
                >
                  <div className="flex items-center justify-between">
                    <h3 className="text-xs font-semibold text-white">
                      {editingCustId ? "Edit Customer" : "Add Customer"}
                    </h3>
                    <label className="flex items-center gap-2 text-xs text-zinc-300 cursor-pointer">
                      <input
                        type="checkbox"
                        checked={custExempt}
                        onChange={(e) => setCustExempt(e.target.checked)}
                        className="rounded border-white/20 bg-zinc-950 text-emerald-500"
                      />
                      <span>Sales Tax Exempt</span>
                    </label>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-3">
                    <div>
                      <label className={labelCls}>Customer name</label>
                      <input
                        type="text"
                        placeholder="Customer Name *"
                        value={custName}
                        onChange={(e) => setCustName(e.target.value)}
                        required
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className={labelCls}>Company name</label>
                      <input
                        type="text"
                        placeholder="Optional company"
                        value={custCompanyName}
                        onChange={(e) => setCustCompanyName(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className={labelCls}>Billing email</label>
                      <input
                        type="email"
                        placeholder="billing@client.com"
                        value={custEmail}
                        onChange={(e) => setCustEmail(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className={labelCls}>Phone</label>
                      <input
                        type="tel"
                        placeholder="Optional phone"
                        value={custPhone}
                        onChange={(e) => setCustPhone(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                    <div>
                      <label className={labelCls}>Payment terms</label>
                      <Select
                        aria-label="Customer Terms"
                        value={custTerms}
                        onChange={(e) => setCustTerms(e.target.value)}
                      >
                        <option value="Due on Receipt">Due on Receipt</option>
                        <option value="Net 15">Net 15</option>
                        <option value="Net 30">Net 30</option>
                        <option value="Net 60">Net 60</option>
                      </Select>
                    </div>
                  </div>

                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                    <input
                      type="text"
                      placeholder="Billing address (optional)"
                      value={custAddress}
                      onChange={(e) => setCustAddress(e.target.value)}
                      className={inputCls}
                    />
                    <input
                      type="text"
                      placeholder="Shipping address (optional)"
                      value={custShippingAddress}
                      onChange={(e) => setCustShippingAddress(e.target.value)}
                      className={inputCls}
                    />
                  </div>

                  <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-3">
                    <input
                      type="text"
                      placeholder="Tax exemption certificate / notes (optional)"
                      value={custExemptNotes}
                      onChange={(e) => setCustExemptNotes(e.target.value)}
                      className={`${inputCls} flex-1`}
                    />
                    <div className="flex items-center gap-2 shrink-0">
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        onClick={() => {
                          resetCustForm();
                          setShowForm(false);
                        }}
                      >
                        Cancel
                      </Button>
                      <Button type="submit" variant="primary" size="sm" glow isLoading={busy}>
                        {editingCustId ? "Update Customer" : "Save Customer"}
                      </Button>
                    </div>
                  </div>
                </form>
              </div>
            )}

            <div className="space-y-3">
              <DataTable
                columns={
                  [
                    {
                      key: "name",
                      label: "Customer",
                      sortable: true,
                      render: (cu) => (
                        <>
                          <div className="font-medium text-white flex items-center gap-1.5 flex-wrap">
                            <span>{cu.name}</span>
                            {cu.companyName && <span className="text-zinc-400 font-normal">({cu.companyName})</span>}
                            {cu.isTaxExempt && (
                              <Badge variant="neutral" size="sm">
                                Tax Exempt
                              </Badge>
                            )}
                            {cu.active === false && (
                              <Badge variant="neutral" size="sm">
                                Archived
                              </Badge>
                            )}
                          </div>
                          <div className="text-[11px] text-zinc-400">
                            {cu.defaultTerms}
                            {cu.email ? ` · ${cu.email}` : ""}
                          </div>
                        </>
                      ),
                    },
                    {
                      key: "openBalance",
                      label: "Unpaid Invoices",
                      sortable: true,
                      align: "right",
                      cellClassName: "font-mono tabular-nums text-emerald-400 font-semibold whitespace-nowrap",
                      render: (cu) => formatCurrency(cu.openBalance || 0),
                    },
                    {
                      key: "retainerBalance",
                      label: "Retainers",
                      sortable: true,
                      align: "right",
                      cellClassName: "font-mono tabular-nums text-zinc-200 font-semibold whitespace-nowrap",
                      render: (cu) => formatCurrency(cu.retainerBalance || 0),
                    },
                    {
                      key: "actions",
                      label: "Actions",
                      align: "right",
                      cellClassName: "whitespace-nowrap space-x-1",
                      render: (cu) => (
                        <>
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={() => {
                              setEditingCustId(cu.id);
                              setCustName(cu.name);
                              setCustCompanyName(cu.companyName || "");
                              setCustEmail(cu.email || "");
                              setCustPhone(cu.phone || "");
                              setCustAddress(cu.billingAddress || "");
                              setCustShippingAddress(cu.shippingAddress || "");
                              setCustTerms(cu.defaultTerms || "Net 30");
                              setCustExempt(Boolean(cu.isTaxExempt));
                              setCustExemptNotes(cu.taxExemptionNotes || "");
                              setShowForm(true);
                              scrollToForm();
                            }}
                          >
                            Edit
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={() => handleToggleCustomerActive(cu)}
                          >
                            {cu.active === false ? "Restore" : "Archive"}
                          </Button>
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={() => handleDeleteCustomer(cu)}
                            className="hover:text-red-400 hover:bg-red-500/10"
                          >
                            Delete
                          </Button>
                        </>
                      ),
                    },
                  ] satisfies DataTableColumn<Customer>[]
                }
                data={pagedCustomers}
                rowKey={(cu) => cu.id}
                mobileCardRender={(cu) => (
                  <div className="p-3.5 space-y-2 text-xs">
                    <div className="flex items-start justify-between gap-2.5">
                      <div className="min-w-0 flex-1">
                        <div className="font-medium text-white flex items-center gap-1.5 flex-wrap">
                          <span className="break-words">{cu.name}</span>
                          {cu.isTaxExempt && (
                            <Badge variant="neutral" size="sm">
                              Tax Exempt
                            </Badge>
                          )}
                        </div>
                        <div className="text-[11px] text-zinc-400 break-words mt-0.5">
                          {cu.defaultTerms}
                          {cu.email ? ` · ${cu.email}` : ""}
                        </div>
                      </div>
                      <div className="text-right shrink-0 space-y-0.5">
                        <div className="font-mono tabular-nums text-emerald-400 font-semibold whitespace-nowrap">
                          {formatCurrency(cu.openBalance || 0)}
                        </div>
                        <div className="text-[11px] font-mono tabular-nums text-zinc-400 whitespace-nowrap">
                          Ret: {formatCurrency(cu.retainerBalance || 0)}
                        </div>
                      </div>
                    </div>
                    <div className="flex justify-end gap-1.5 pt-1 border-t border-white/[0.06]">
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => {
                          setEditingCustId(cu.id);
                          setCustName(cu.name);
                          setCustEmail(cu.email || "");
                          setCustPhone(cu.phone || "");
                          setCustAddress(cu.billingAddress || "");
                          setCustTerms(cu.defaultTerms || "Net 30");
                          setCustExempt(Boolean(cu.isTaxExempt));
                          setShowForm(true);
                          scrollToForm();
                        }}
                      >
                        Edit
                      </Button>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        onClick={() => handleDeleteCustomer(cu)}
                        className="hover:text-red-400 hover:bg-red-500/10"
                      >
                        Delete
                      </Button>
                    </div>
                  </div>
                )}
                sortField={sortField}
                sortDirection={sortDir}
                onSort={handleSort}
                emptyState={
                  <div className="p-8 text-center text-zinc-500 rounded-xl border border-white/10 bg-[#0a0c10]">
                    {searchQuery
                      ? `No customers match “${searchQuery}”.`
                      : "No customers yet. Click “+ Add Customer” or “Sync from History”."}
                  </div>
                }
              />
              <Pagination currentPage={safePage} totalPages={totalPages} onPageChange={setPage} />
            </div>
          </div>
        ) : (
          <div className="space-y-4">
            {(showForm || applyRetId !== null) && (
              <div ref={formRef} className="space-y-3">
                {showForm && (
                  <form
                    onSubmit={handleCreateRetainer}
                    className="bg-[#0a0c10] border border-white/10 rounded-xl p-4 space-y-3"
                  >
                    <div>
                      <h3 className="text-xs font-semibold text-white">
                        Record Customer Retainer
                      </h3>
                      <p className="text-[11px] text-zinc-400 mt-0.5">
                        Upfront client deposits held as unearned revenue until applied to an invoice.
                      </p>
                    </div>
                    <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
                      <div>
                        <label className={labelCls}>Customer</label>
                        <Select
                          aria-label="Retainer Customer"
                          value={retCustomerId}
                          onChange={(e) => setRetCustomerId(e.target.value)}
                          required
                        >
                          <option value="">Select Customer...</option>
                          {customers.map((c) => (
                            <option key={c.id} value={c.id}>
                              {c.name}
                            </option>
                          ))}
                        </Select>
                      </div>
                      <div>
                        <label className={labelCls}>Deposit to</label>
                        <Select
                          aria-label="Deposit Account"
                          value={retDepositId}
                          onChange={(e) => setRetDepositId(e.target.value)}
                          required
                        >
                          {depositAccounts.map((a) => (
                            <option key={a.id} value={a.id}>
                              {a.code} — {a.name}
                            </option>
                          ))}
                        </Select>
                      </div>
                      <div>
                        <label className={labelCls}>Date received</label>
                        <input
                          type="date"
                          value={retDate}
                          onChange={(e) => setRetDate(e.target.value)}
                          required
                          className={inputCls}
                        />
                      </div>
                      <div className="grid grid-cols-1 min-[360px]:grid-cols-2 gap-2">
                        <div>
                          <label className={labelCls}>Amount ($)</label>
                          <input
                            type="number"
                            step="0.01"
                            min="0.01"
                            placeholder="0.00"
                            value={retAmount}
                            onChange={(e) => setRetAmount(e.target.value)}
                            required
                            className={`${inputCls} font-mono`}
                          />
                        </div>
                        <div>
                          <label className={labelCls}>Method</label>
                          <Select
                            aria-label="Retainer Payment Method"
                            value={retMethod}
                            onChange={(e) => setRetMethod(e.target.value)}
                          >
                            <option value="WIRE">Wire / ACH</option>
                            <option value="CHECK">Check</option>
                            <option value="CARD">Card</option>
                            <option value="CASH">Cash</option>
                          </Select>
                        </div>
                      </div>
                    </div>
                    <div className="flex flex-col sm:flex-row items-stretch sm:items-end gap-3">
                      <div className="sm:w-72">
                        <label className={labelCls}>Linked Bank Deposit (Optional)</label>
                        <Select
                          aria-label="Linked Bank Deposit"
                          value={retBankTxId}
                          onChange={(e) => setRetBankTxId(e.target.value)}
                        >
                          <option value="">None (Unmatched Retainer)</option>
                          {depositTxs.map((tx) => (
                            <option key={tx.id} value={tx.id}>
                              {formatDate(tx.date)} · {tx.description} ({formatCurrency(tx.amount)})
                            </option>
                          ))}
                        </Select>
                      </div>
                      <input
                        type="text"
                        placeholder="Notes (optional)"
                        value={retNotes}
                        onChange={(e) => setRetNotes(e.target.value)}
                        className={`${inputCls} flex-1`}
                      />
                      <div className="flex items-center gap-2 shrink-0">
                        <Button type="button" variant="secondary" size="sm" onClick={() => setShowForm(false)}>
                          Cancel
                        </Button>
                        <Button type="submit" variant="primary" size="sm" glow isLoading={busy}>
                          Receive Retainer Deposit
                        </Button>
                      </div>
                    </div>
                  </form>
                )}

                {applyRetId && (
                  <form
                    onSubmit={handleApplyRetainer}
                    className="bg-[#0a0c10] border border-emerald-500/25 rounded-xl p-4 space-y-3"
                  >
                    <h4 className="text-xs font-semibold text-emerald-300">
                      Apply Retainer #{applyRetId} to Open Invoice
                    </h4>
                    <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
                      <Select
                        aria-label="Target Invoice"
                        value={applyInvId}
                        onChange={(e) => setApplyInvId(e.target.value)}
                      >
                        <option value="">Select Open Invoice...</option>
                        {openInvoices.map((inv) => (
                          <option key={inv.id} value={inv.id}>
                            {inv.invoiceNumber} — {inv.clientName} (
                            {formatCurrency(inv.balanceDue ?? inv.totalAmount)} due)
                          </option>
                        ))}
                      </Select>
                      <input
                        type="number"
                        step="0.01"
                        min="0.01"
                        placeholder="Apply $"
                        value={applyAmt}
                        onChange={(e) => setApplyAmt(e.target.value)}
                        className={`${inputCls} font-mono`}
                      />
                      <input
                        type="date"
                        value={applyDate}
                        onChange={(e) => setApplyDate(e.target.value)}
                        className={inputCls}
                      />
                    </div>
                    <div className="flex justify-end gap-2">
                      <Button type="button" variant="secondary" size="sm" onClick={() => setApplyRetId(null)}>
                        Cancel
                      </Button>
                      <Button type="submit" variant="primary" size="sm" glow isLoading={busy}>
                        Apply to Invoice
                      </Button>
                    </div>
                  </form>
                )}
              </div>
            )}

            <div className="space-y-3">
              <DataTable
                columns={
                  [
                    {
                      key: "retainerNumber",
                      label: "Retainer",
                      sortable: true,
                      render: (r) => (
                        <div className="font-medium text-white flex items-center gap-2">
                          <span>{r.retainerNumber} — {r.customer?.name}</span>
                          <Badge
                            variant={
                              r.status === "OPEN" || r.status === "PARTIALLY_APPLIED"
                                ? "success"
                                : "neutral"
                            }
                            size="sm"
                          >
                            {r.status}
                          </Badge>
                        </div>
                      ),
                    },
                    {
                      key: "receivedDate",
                      label: "Received",
                      sortable: true,
                      cellClassName: "text-zinc-300 whitespace-nowrap",
                      render: (r) => (
                        <>
                          <div>{formatDate(r.receivedDate)}</div>
                          <div className="text-[11px] text-zinc-400">{r.depositAccount?.name}</div>
                        </>
                      ),
                    },
                    {
                      key: "remainingAmount",
                      label: "Remaining",
                      sortable: true,
                      align: "right",
                      cellClassName: "font-mono tabular-nums whitespace-nowrap",
                      render: (r) => (
                        <>
                          <div className="font-semibold text-emerald-400">
                            {formatCurrency(r.remainingAmount)}
                          </div>
                          <div className="text-[11px] text-zinc-500">
                            of {formatCurrency(r.originalAmount)}
                          </div>
                        </>
                      ),
                    },
                    {
                      key: "actions",
                      label: "Actions",
                      align: "right",
                      cellClassName: "whitespace-nowrap space-x-1",
                      render: (r) => (
                        <>
                          {r.remainingAmount > 0 && r.status !== "VOIDED" && (
                            <Button
                              type="button"
                              variant="secondary"
                              size="sm"
                              onClick={() => {
                                setApplyRetId(r.id);
                                setApplyAmt(String(r.remainingAmount));
                                scrollToForm();
                              }}
                            >
                              Apply to Invoice
                            </Button>
                          )}
                          {(!r.applications || r.applications.length === 0) &&
                            r.status !== "VOIDED" && (
                              <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                onClick={() => handleVoidRetainer(r)}
                                className="hover:text-red-400 hover:bg-red-500/10"
                              >
                                Void
                              </Button>
                            )}
                        </>
                      ),
                    },
                  ] satisfies DataTableColumn<CustomerRetainer>[]
                }
                data={pagedRetainers}
                rowKey={(r) => r.id}
                mobileCardRender={(r) => (
                  <div className="p-3.5 space-y-2 text-xs">
                    <div className="flex items-start justify-between gap-2.5">
                      <div className="min-w-0 flex-1">
                        <div className="font-medium text-white flex items-center gap-1.5 flex-wrap">
                          <span className="break-words">{r.retainerNumber} — {r.customer?.name}</span>
                          <Badge
                            variant={
                              r.status === "OPEN" || r.status === "PARTIALLY_APPLIED"
                                ? "success"
                                : "neutral"
                            }
                            size="sm"
                          >
                            {r.status}
                          </Badge>
                        </div>
                        <div className="text-[11px] text-zinc-400 mt-0.5">
                          {formatDate(r.receivedDate)}
                          {r.depositAccount?.name ? ` · ${r.depositAccount.name}` : ""}
                        </div>
                      </div>
                      <div className="text-right shrink-0">
                        <div className="font-mono tabular-nums font-semibold text-emerald-400 whitespace-nowrap">
                          {formatCurrency(r.remainingAmount)}
                        </div>
                        <div className="text-[11px] font-mono tabular-nums text-zinc-500 whitespace-nowrap">
                          of {formatCurrency(r.originalAmount)}
                        </div>
                      </div>
                    </div>
                    {r.status !== "VOIDED" && (r.remainingAmount > 0 || !r.applications || r.applications.length === 0) && (
                      <div className="flex justify-end gap-1.5 pt-1 border-t border-white/[0.06] flex-wrap">
                        {r.remainingAmount > 0 && (
                          <Button
                            type="button"
                            variant="secondary"
                            size="sm"
                            onClick={() => {
                              setApplyRetId(r.id);
                              setApplyAmt(String(r.remainingAmount));
                              scrollToForm();
                            }}
                          >
                            Apply to Invoice
                          </Button>
                        )}
                        {(!r.applications || r.applications.length === 0) && (
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            onClick={() => handleVoidRetainer(r)}
                            className="hover:text-red-400 hover:bg-red-500/10"
                          >
                            Void
                          </Button>
                        )}
                      </div>
                    )}
                  </div>
                )}
                sortField={sortField}
                sortDirection={sortDir}
                onSort={handleSort}
                emptyState={
                  <div className="p-8 text-center text-zinc-500 rounded-xl border border-white/10 bg-[#0a0c10]">
                    {searchQuery
                      ? `No retainers match “${searchQuery}”.`
                      : "No customer retainers recorded yet."}
                  </div>
                }
              />
              <Pagination currentPage={safePage} totalPages={totalPages} onPageChange={setPage} />
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}
