import { useState, useEffect, useRef, useCallback, useMemo } from "react";
import { createPortal } from "react-dom";
import { Modal } from "./ui/Modal";
import { Button } from "./ui/Button";
import { Badge, type BadgeVariant } from "./ui/Badge";
import { DataTable, type DataTableColumn } from "./ui/DataTable";
import { Input } from "./ui/Input";
import { LoadingSpinner } from "./ui/LoadingSpinner";
import Pagination from "./ui/Pagination";
import { Select } from "./ui/Select";
import { useConfirm } from "./ui/confirmContext";
import DetailDrawer from "./DetailDrawer";
import { InvoiceEditorModal } from "./invoicing/InvoiceEditorModal";
import { InvoiceMatchPaymentModal } from "./invoicing/InvoiceMatchPaymentModal";
import { InvoicePrintModal } from "./invoicing/InvoicePrintModal";
import {
  getInvoices,
  getCustomers,
  createInvoice,
  updateInvoice,
  deleteInvoice,
  matchInvoicePayment,
  markInvoicePaidCash,
  unmatchInvoicePayment,
  createInvoiceCreditMemo,
  writeOffInvoiceBadDebt,
  getInvoiceCandidates,
  getChartAccounts,
} from "../services/api";
import type {
  Invoice,
  InvoiceSummary,
  InvoiceLineItem,
  CreateInvoiceInput,
  Customer,
  ScoredDepositCandidate,
  ChartAccount,
} from "../types/models";
import { getGroupedAccounts } from "../utils/accountHierarchy";
import { calculateDueDateFromTerms, formatDate, toLocalISODate } from "../utils/dateUtils";
import { formatCurrency, fromCents, toCents } from "../utils/formatCurrency";
import { normalizeInvoiceNumber } from "../utils/invoiceNumber";

interface InvoicingModalProps {
  isOpen: boolean;
  suspended?: boolean;
  inline?: boolean;
  onClose: () => void;
  onInvoicesUpdated?: () => void;
  /** When set, opens the invoice preview or editor for this invoice once loaded. */
  initialInvoiceId?: number;
  initialMode?: "inspect" | "edit" | "print";
  companyName?: string;
  companyIcon?: string;
  companyEmail?: string;
  companyPhone?: string;
  companyAddress?: string;
}

export type InvoiceSortField = "invoiceNumber" | "clientName" | "date" | "amount" | "status";
export type SortDirection = "asc" | "desc";

function getStatusBadgeProps(st: string): { variant: BadgeVariant; glow?: boolean; label: string } {
  switch (st) {
    case "PAID":
      return { variant: "success", glow: true, label: "PAID" };
    case "PARTIALLY_PAID":
      return { variant: "warning", label: "PARTIAL" };
    case "SENT":
      return { variant: "info", label: "SENT" };
    case "OVERDUE":
      return { variant: "danger", glow: true, label: "OVERDUE" };
    case "WRITTEN_OFF":
      return { variant: "danger", label: "WRITTEN OFF" };
    case "VOID":
      return { variant: "neutral", label: "VOID" };
    default:
      return { variant: "neutral", label: st };
  }
}

function getErrMessage(err: unknown, fallback: string): string {
  return err instanceof Error && err.message ? err.message : fallback;
}

export default function InvoicingModal({
  isOpen,
  suspended = false,
  inline = false,
  onClose,
  onInvoicesUpdated,
  initialInvoiceId,
  initialMode = "print",
  companyName = "Unnamed Company",
  companyIcon = "",
  companyEmail = "",
  companyPhone = "",
  companyAddress = "",
}: InvoicingModalProps) {
  const { confirm, alert } = useConfirm();

  const [invoices, setInvoices] = useState<Invoice[]>([]);
  const [summary, setSummary] = useState<InvoiceSummary | null>(null);
  const [accounts, setAccounts] = useState<ChartAccount[]>([]);
  const [customers, setCustomers] = useState<Customer[]>([]);
  const [isLoading, setIsLoading] = useState(false);
  const [statusFilter, setStatusFilter] = useState<string>("ALL");
  const [searchQuery, setSearchQuery] = useState("");
  const [currentPage, setCurrentPage] = useState(1);
  const [openMoreInvoiceId, setOpenMoreInvoiceId] = useState<number | null>(null);
  const [menuPosition, setMenuPosition] = useState<{ top: number; right: number; openUp: boolean } | null>(null);
  const [sortField, setSortField] = useState<InvoiceSortField>("date");
  const [sortDirection, setSortDirection] = useState<SortDirection>("desc");
  const [asOfNow] = useState(() => Date.now());
  const [adjustmentModal, setAdjustmentModal] = useState<{
    mode: "credit_memo" | "write_off";
    invoice: Invoice;
  } | null>(null);
  const [adjAmount, setAdjAmount] = useState("");
  const [adjDate, setAdjDate] = useState(() => toLocalISODate(new Date()));
  const [adjReason, setAdjReason] = useState("");
  const [unmatchMultiInvoice, setUnmatchMultiInvoice] = useState<Invoice | null>(null);

  const handleSort = (field: InvoiceSortField) => {
    if (sortField === field) {
      setSortDirection((prev) => (prev === "asc" ? "desc" : "asc"));
    } else {
      setSortField(field);
      if (field === "date" || field === "amount") {
        setSortDirection("desc");
      } else {
        setSortDirection("asc");
      }
    }
  };

  const sortedInvoices = useMemo(() => {
    return [...invoices].sort((a, b) => {
      let cmp = 0;
      switch (sortField) {
        case "invoiceNumber": {
          const numA = a.invoiceNumber || `INV-${a.id}`;
          const numB = b.invoiceNumber || `INV-${b.id}`;
          cmp = numA.localeCompare(numB, undefined, { numeric: true, sensitivity: "base" });
          break;
        }
        case "clientName": {
          const nameA = a.clientName || "";
          const nameB = b.clientName || "";
          cmp = nameA.localeCompare(nameB, undefined, { sensitivity: "base" });
          break;
        }
        case "date": {
          const dateA = new Date(a.issueDate || a.createdAt).getTime() || 0;
          const dateB = new Date(b.issueDate || b.createdAt).getTime() || 0;
          cmp = dateA - dateB;
          if (cmp === 0) {
            const dueA = new Date(a.dueDate || 0).getTime() || 0;
            const dueB = new Date(b.dueDate || 0).getTime() || 0;
            cmp = dueA - dueB;
          }
          break;
        }
        case "amount": {
          cmp = toCents(a.totalAmount) - toCents(b.totalAmount);
          break;
        }
        case "status": {
          const stA = a.status || "";
          const stB = b.status || "";
          cmp = stA.localeCompare(stB, undefined, { sensitivity: "base" });
          break;
        }
      }
      if (cmp === 0) {
        cmp = b.id - a.id;
      }
      return sortDirection === "asc" ? cmp : -cmp;
    });
  }, [invoices, sortField, sortDirection]);

  // Editor State
  const [isEditorOpen, setIsEditorOpen] = useState(false);
  const [editingId, setEditingId] = useState<number | null>(null);
  const [customerId, setCustomerId] = useState<number | null>(null);
  const [clientName, setClientName] = useState("");
  const [clientEmail, setClientEmail] = useState("");
  const [clientAddress, setClientAddress] = useState("");
  const [invoiceNumber, setInvoiceNumber] = useState("");
  const [issueDate, setIssueDate] = useState("");
  const [dueDate, setDueDate] = useState("");
  const [paymentTerms, setPaymentTerms] = useState("Net 30");
  const [notes, setNotes] = useState("");
  const [status, setStatus] = useState("SENT");
  const [categoryAccountId, setCategoryAccountId] = useState<number | null>(null);
  const [taxRate, setTaxRate] = useState<number>(0);
  const [lineItems, setLineItems] = useState<InvoiceLineItem[]>([
    { description: "", quantity: 1, unitPrice: 0, amount: 0 },
  ]);
  const [isSaving, setIsSaving] = useState(false);

  // Match Payment State
  const [matchingInvoice, setMatchingInvoice] = useState<Invoice | null>(null);
  const [candidates, setCandidates] = useState<ScoredDepositCandidate[]>([]);
  const [isLoadingCandidates, setIsLoadingCandidates] = useState(false);
  const [isMatching, setIsMatching] = useState(false);

  // Print Preview & Detail Drawer State
  const [previewInvoice, setPreviewInvoice] = useState<Invoice | null>(null);
  const [inspectingInvoiceId, setInspectingInvoiceId] = useState<number | null>(null);

  // Deep-link state: set whenever the modal opens with initialInvoiceId,
  // consumed by loadInvoices once the requested invoice has been fetched.
  const deepLinkPendingRef = useRef<{ id: number; mode: "inspect" | "edit" | "print" } | null>(null);

  const handleOpenEdit = useCallback((inv: Invoice) => {
    setEditingId(inv.id);
    setCustomerId(inv.customerId || null);
    setClientName(inv.clientName);
    setClientEmail(inv.clientEmail || "");
    setClientAddress(inv.clientAddress || "");
    setInvoiceNumber(inv.invoiceNumber);
    setIssueDate(inv.issueDate ? inv.issueDate.split("T")[0] : "");
    setDueDate(inv.dueDate ? inv.dueDate.split("T")[0] : "");
    setPaymentTerms(inv.paymentTerms || "Net 30");
    setNotes(inv.notes || "");
    setStatus(inv.status);
    setCategoryAccountId(inv.categoryAccountId || null);
    setTaxRate(inv.taxRate || 0);

    let items: InvoiceLineItem[] = [];
    try {
      if (inv.items) {
        const parsed = JSON.parse(inv.items);
        if (Array.isArray(parsed)) items = parsed;
      }
    } catch {
      items = [];
    }
    if (items.length === 0) {
      items = [{ description: "Services", quantity: 1, unitPrice: inv.totalAmount, amount: inv.totalAmount }];
    }
    setLineItems(items);
    setIsEditorOpen(true);
  }, []);

  const loadAccounts = useCallback(async () => {
    try {
      const [accs, custRes] = await Promise.all([
        getChartAccounts("REVENUE"),
        typeof getCustomers === "function"
          ? Promise.resolve(getCustomers({ activeOnly: true })).catch(() => ({ customers: [] }))
          : Promise.resolve({ customers: [] }),
      ]);
      setAccounts(accs || []);
      setCustomers(custRes?.customers || []);
    } catch (err: unknown) {
      console.error("Failed to load revenue accounts:", err);
    }
  }, []);

  const loadInvoices = useCallback(async () => {
    setIsLoading(true);
    try {
      const res = await getInvoices({
        status: statusFilter,
        search: searchQuery,
      });
      setInvoices(res.invoices);
      setSummary(res.summary);
      if (deepLinkPendingRef.current != null) {
        const target = deepLinkPendingRef.current;
        const found = res.invoices.find((i) => i.id === target.id);
        deepLinkPendingRef.current = null;
        if (found) {
          if (target.mode === "edit") {
            handleOpenEdit(found);
          } else if (target.mode === "inspect") {
            setInspectingInvoiceId(found.id);
          } else {
            setPreviewInvoice(found);
          }
        }
      }
    } catch (err: unknown) {
      console.error("Failed to load invoices:", err);
    } finally {
      setIsLoading(false);
    }
  }, [statusFilter, searchQuery, handleOpenEdit]);

  useEffect(() => {
    let active = true;
    void Promise.resolve().then(() => {
      if (!active) return;
      if (isOpen) {
        deepLinkPendingRef.current =
          initialInvoiceId != null
            ? { id: initialInvoiceId, mode: initialMode }
            : null;
        void loadInvoices();
        void loadAccounts();
      } else {
        deepLinkPendingRef.current = null;
        setInspectingInvoiceId(null);
        setIsEditorOpen(false);
        setMatchingInvoice(null);
        setPreviewInvoice(null);
      }
    });
    return () => {
      active = false;
    };
  }, [isOpen, initialInvoiceId, initialMode, loadInvoices, loadAccounts]);

  useEffect(() => {
    if (openMoreInvoiceId === null) return;
    const handlePointerDown = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null;
      if (!target?.closest("[data-invoice-actions-menu]")) {
        setOpenMoreInvoiceId(null);
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpenMoreInvoiceId(null);
      }
    };
    document.addEventListener("mousedown", handlePointerDown);
    document.addEventListener("keydown", handleKeyDown);
    return () => {
      document.removeEventListener("mousedown", handlePointerDown);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [openMoreInvoiceId]);

  if (!isOpen) return null;

  const groupedRevenueAccounts = getGroupedAccounts(accounts, ["REVENUE"]);

  const handleOpenCreate = () => {
    setEditingId(null);
    setCustomerId(null);
    setClientName("");
    setClientEmail("");
    setClientAddress("");
    setInvoiceNumber("");
    const today = toLocalISODate();
    const net30 = calculateDueDateFromTerms(today, "Net 30");
    setIssueDate(today);
    setDueDate(net30);
    setPaymentTerms("Net 30");
    setNotes("Thank you for your business!");
    setStatus("SENT");
    setCategoryAccountId(accounts[0]?.id || null);
    setTaxRate(0);
    setLineItems([
      { description: "Professional Services / Project Deliverables", quantity: 1, unitPrice: 500, amount: 500 },
    ]);
    setIsEditorOpen(true);
  };

  const handleLineItemChange = (idx: number, patch: Partial<InvoiceLineItem>) => {
    setLineItems((prev) =>
      prev.map((item, i) => {
        if (i !== idx) return item;
        const updated = { ...item, ...patch };
        if (
          patch.quantity !== undefined ||
          patch.unitPrice !== undefined ||
          patch.discountPercent !== undefined
        ) {
          const grossCents = Math.round(updated.quantity * toCents(updated.unitPrice));
          const discPct = Math.min(100, Math.max(0, Number(updated.discountPercent) || 0));
          const discCents = Math.round((grossCents * discPct) / 100);
          updated.discountPercent = discPct;
          updated.discountAmount = fromCents(discCents);
          updated.amount = fromCents(Math.max(0, grossCents - discCents));
        }
        return updated;
      })
    );
  };

  const handleAddLineItem = () => {
    setLineItems((prev) => [
      ...prev,
      { description: "", quantity: 1, unitPrice: 0, amount: 0 },
    ]);
  };

  const handleRemoveLineItem = (idx: number) => {
    if (lineItems.length <= 1) return;
    setLineItems((prev) => prev.filter((_, i) => i !== idx));
  };

  const handleSaveInvoice = async () => {
    if (editingId !== null && !invoiceNumber.trim()) {
      await alert({
        title: "Validation Error",
        message: "Invoice number is required (e.g. INV-2026-001).",
        variant: "danger",
      });
      return;
    }
    let normalizedInvNumber: string | undefined;
    if (invoiceNumber.trim()) {
      const norm = normalizeInvoiceNumber(invoiceNumber);
      if (norm.error) {
        await alert({
          title: "Validation Error",
          message: norm.error,
          variant: "danger",
        });
        return;
      }
      normalizedInvNumber = norm.value;
      setInvoiceNumber(norm.value);
    }
    if (!clientName.trim()) {
      await alert({ title: "Validation Error", message: "Client name is required.", variant: "danger" });
      return;
    }
    if (lineItems.some((it) => !it.description.trim() || toCents(it.amount) <= 0)) {
      await alert({
        title: "Validation Error",
        message: "Please ensure all line items have descriptions and valid amounts.",
        variant: "danger",
      });
      return;
    }
    if (taxRate < 0 || taxRate > 100 || !Number.isFinite(taxRate)) {
      await alert({
        title: "Validation Error",
        message: "Tax rate must be between 0% and 100%.",
        variant: "danger",
      });
      return;
    }

    setIsSaving(true);
    try {
      const payload: CreateInvoiceInput = {
        invoiceNumber: normalizedInvNumber,
        customerId: customerId || undefined,
        clientName: clientName.trim(),
        clientEmail: clientEmail.trim(),
        clientAddress: clientAddress.trim(),
        issueDate: issueDate || undefined,
        dueDate: dueDate || undefined,
        items: lineItems,
        taxRate: Number(taxRate) || 0,
        notes: notes.trim(),
        paymentTerms,
        status,
        categoryAccountId: categoryAccountId || undefined,
      };

      if (editingId) {
        await updateInvoice(editingId, payload);
      } else {
        await createInvoice(payload);
      }

      setIsEditorOpen(false);
      await loadInvoices();
      if (onInvoicesUpdated) onInvoicesUpdated();
    } catch (err: unknown) {
      console.error("Failed to save invoice:", err);
      await alert({
        title: "Error Saving Invoice",
        message: getErrMessage(err, "Failed to save invoice."),
        variant: "danger",
      });
    } finally {
      setIsSaving(false);
    }
  };

  const handleDelete = async (inv: Invoice) => {
    const ok = await confirm({
      title: "Delete Invoice",
      message: `Are you sure you want to delete invoice ${inv.invoiceNumber} for ${inv.clientName}?`,
      confirmText: "Delete Invoice",
      variant: "danger",
    });
    if (!ok) return;

    try {
      await deleteInvoice(inv.id);
      await loadInvoices();
      if (onInvoicesUpdated) onInvoicesUpdated();
    } catch (err: unknown) {
      console.error("Failed to delete invoice:", err);
      await alert({
        title: "Error",
        message: getErrMessage(err, "Failed to delete invoice."),
        variant: "danger",
      });
    }
  };

  const handleOpenMatchPayment = async (inv: Invoice) => {
    setMatchingInvoice(inv);
    setIsLoadingCandidates(true);
    try {
      const res = await getInvoiceCandidates(inv.id);
      setCandidates(res.candidates);
    } catch (err: unknown) {
      console.error("Failed to load candidate deposits:", err);
    } finally {
      setIsLoadingCandidates(false);
    }
  };

  const handleConfirmMatchPayment = async (bankTransactionId: number, feeAmount?: number) => {
    if (!matchingInvoice) return;
    setIsMatching(true);
    try {
      const res = await matchInvoicePayment(
        matchingInvoice.id,
        bankTransactionId,
        feeAmount && feeAmount > 0 ? { feeAmount } : undefined
      );
      setMatchingInvoice(null);
      await loadInvoices();
      if (onInvoicesUpdated) onInvoicesUpdated();
      await alert({
        title: "Payment Matched!",
        message: res.message || "Invoice marked as paid and reconciled to bank deposit.",
        variant: "primary",
      });
    } catch (err: unknown) {
      console.error("Failed to match payment:", err);
      await alert({
        title: "Match Failed",
        message: getErrMessage(err, "Failed to link payment."),
        variant: "danger",
      });
    } finally {
      setIsMatching(false);
    }
  };

  const handlePayCash = async (inv: Invoice) => {
    const bal =
      inv.balanceDue !== undefined && inv.balanceDue > 0
        ? inv.balanceDue
        : inv.totalAmount;
    const ok = await confirm({
      title: "Mark Paid in Cash",
      message: `Record a cash payment of ${formatCurrency(bal)} for invoice ${inv.invoiceNumber} (${inv.clientName})? This posts directly to Cash on Hand (1030).`,
      confirmText: "Confirm Cash Payment",
    });
    if (!ok) return;

    setIsMatching(true);
    try {
      const res = await markInvoicePaidCash(inv.id);
      setMatchingInvoice(null);
      await loadInvoices();
      if (onInvoicesUpdated) onInvoicesUpdated();
      await alert({
        title: "Marked Paid in Cash",
        message: res.message || `Invoice ${inv.invoiceNumber} marked as PAID IN CASH.`,
        variant: "primary",
      });
    } catch (err: unknown) {
      console.error("Failed to mark invoice paid in cash:", err);
      await alert({
        title: "Cash Payment Failed",
        message: getErrMessage(err, "Failed to record cash payment."),
        variant: "danger",
      });
    } finally {
      setIsMatching(false);
    }
  };

  const handleWriteOff = (inv: Invoice) => {
    const bal = inv.balanceDue ?? inv.totalAmount;
    setAdjustmentModal({ mode: "write_off", invoice: inv });
    setAdjAmount(bal.toFixed(2));
    setAdjDate(toLocalISODate(new Date()));
    setAdjReason("Uncollectible bad debt write-off");
  };

  const handleIssueFullCreditMemo = (inv: Invoice) => {
    const bal = inv.balanceDue ?? inv.totalAmount;
    setAdjustmentModal({ mode: "credit_memo", invoice: inv });
    setAdjAmount(bal.toFixed(2));
    setAdjDate(toLocalISODate(new Date()));
    setAdjReason("Customer credit memo adjustment");
  };

  const handleSubmitAdjustment = async () => {
    if (!adjustmentModal) return;
    const { mode, invoice: inv } = adjustmentModal;
    const parsedAmt = parseFloat(adjAmount);
    if (!parsedAmt || Number.isNaN(parsedAmt) || parsedAmt <= 0) {
      await alert({
        title: "Invalid Amount",
        message: "Please enter a positive adjustment amount.",
        variant: "danger",
      });
      return;
    }
    setIsMatching(true);
    try {
      if (mode === "write_off") {
        await writeOffInvoiceBadDebt(inv.id, {
          amount: parsedAmt,
          writeOffDate: adjDate || undefined,
          reason: adjReason.trim() || "Uncollectible bad debt write-off",
        });
      } else {
        await createInvoiceCreditMemo(inv.id, {
          amount: parsedAmt,
          creditDate: adjDate || undefined,
          reason: adjReason.trim() || "Customer credit memo adjustment",
        });
      }
      setAdjustmentModal(null);
      await loadInvoices();
      if (onInvoicesUpdated) onInvoicesUpdated();
    } catch (err: unknown) {
      await alert({
        title: mode === "write_off" ? "Write-Off Failed" : "Credit Memo Failed",
        message: getErrMessage(
          err,
          mode === "write_off" ? "Failed to write off invoice." : "Failed to issue credit memo."
        ),
        variant: "danger",
      });
    } finally {
      setIsMatching(false);
    }
  };

  const handleUnmatch = async (inv: Invoice) => {
    if ((inv.payments?.length ?? 0) > 1) {
      setUnmatchMultiInvoice(inv);
      return;
    }
    const linked = inv.bankTransaction;
    const targetDesc = linked
      ? `"${linked.description}" (${formatCurrency(linked.amount)} on ${formatDate(linked.date)})`
      : "its linked payment record";
    const ok = await confirm({
      title: "Unlink Payment",
      message: `Unlink ${targetDesc} from invoice ${inv.invoiceNumber}? The invoice will return to SENT status.`,
      confirmText: "Unlink Payment",
      variant: "danger",
    });
    if (!ok) return;

    try {
      await unmatchInvoicePayment(inv.id);
      await loadInvoices();
      if (onInvoicesUpdated) onInvoicesUpdated();
    } catch (err: unknown) {
      console.error("Failed to unmatch payment:", err);
      await alert({
        title: "Error",
        message: getErrMessage(err, "Failed to unmatch payment."),
        variant: "danger",
      });
    }
  };

  const totalPages = Math.max(1, Math.ceil(sortedInvoices.length / 15));
  const safePage = Math.min(currentPage, totalPages);
  const pageInvoices = sortedInvoices.slice((safePage - 1) * 15, safePage * 15);
  const secondaryStatusValue = ["PARTIALLY_PAID", "WRITTEN_OFF", "VOID"].includes(statusFilter)
    ? statusFilter
    : "";

  const renderInvoiceStatusCell = (inv: Invoice) => {
    const linkedTx = inv.bankTransaction;
    const isCash = Boolean(
      linkedTx &&
        ((linkedTx.isManual && linkedTx.fitId?.startsWith("CASH-INV-")) ||
          linkedTx.chartAccount?.code === "1030" ||
          linkedTx.description?.startsWith("Cash Payment —"))
    );
    const badgeProps = getStatusBadgeProps(inv.status);
    return (
      <>
        <Badge variant={badgeProps.variant} glow={badgeProps.glow} size="sm">
          {badgeProps.label}
        </Badge>
        {inv.status === "PAID" && linkedTx && (
          <span
            className="text-[11px] text-emerald-400 block mt-1 truncate max-w-[180px]"
            title={`${linkedTx.description} (${formatCurrency(linkedTx.amount)})`}
          >
            {isCash ? "✓ Cash Receipt" : `✓ ${linkedTx.description}`}
          </span>
        )}
      </>
    );
  };

  const renderInvoiceActions = (inv: Invoice) => {
    const linkedTx = inv.bankTransaction;
    const isOpenStatus =
      inv.status !== "PAID" &&
      inv.status !== "VOID" &&
      inv.status !== "WRITTEN_OFF" &&
      inv.status !== "DRAFT";
    return (
      <div
        className="inline-flex items-center justify-end gap-1.5 flex-wrap"
        data-invoice-actions-menu
        onClick={(e) => e.stopPropagation()}
      >
        {isOpenStatus ? (
          <Button
            type="button"
            variant="primary"
            size="sm"
            onClick={() => {
              setOpenMoreInvoiceId(null);
              void handleOpenMatchPayment(inv);
            }}
          >
            Record Payment
          </Button>
        ) : inv.status === "DRAFT" ? (
          <Button
            type="button"
            variant="secondary"
            size="sm"
            aria-label={`Edit invoice ${inv.invoiceNumber}`}
            onClick={() => {
              setOpenMoreInvoiceId(null);
              handleOpenEdit(inv);
            }}
          >
            Edit
          </Button>
        ) : (
          <Button
            type="button"
            variant="secondary"
            size="sm"
            aria-label={`Print invoice ${inv.invoiceNumber}`}
            onClick={() => {
              setOpenMoreInvoiceId(null);
              setPreviewInvoice(inv);
            }}
          >
            Print
          </Button>
        )}

        <Button
          type="button"
          variant="secondary"
          size="sm"
          aria-label={`Actions for ${inv.invoiceNumber}`}
          aria-expanded={openMoreInvoiceId === inv.id}
          onClick={(e) => {
            if (openMoreInvoiceId === inv.id) {
              setOpenMoreInvoiceId(null);
              setMenuPosition(null);
              return;
            }
            const rect = e.currentTarget.getBoundingClientRect();
            const openUp = window.innerHeight - rect.bottom < 220;
            setMenuPosition({
              top: openUp ? rect.top - 4 : rect.bottom + 4,
              right: Math.max(8, window.innerWidth - rect.right),
              openUp,
            });
            setOpenMoreInvoiceId(inv.id);
          }}
        >
          ⋯
        </Button>

        {openMoreInvoiceId === inv.id &&
          createPortal(
            <div
              data-invoice-actions-menu
              style={
                menuPosition
                  ? {
                      position: "fixed",
                      top: menuPosition.top,
                      right: menuPosition.right,
                      transform: menuPosition.openUp ? "translateY(-100%)" : undefined,
                    }
                  : undefined
              }
              className="w-44 rounded-lg border border-white/15 bg-[#0d1017] shadow-2xl z-[220] py-1 text-left flex flex-col whitespace-normal"
            >
              {inv.status === "DRAFT" && (
                <button
                  type="button"
                  onClick={() => {
                    setOpenMoreInvoiceId(null);
                    void handleOpenMatchPayment(inv);
                  }}
                  className="block w-full text-left px-3 py-1.5 text-xs text-emerald-300 hover:bg-white/10 cursor-pointer"
                >
                  Record Payment
                </button>
              )}
              {(isOpenStatus || inv.status === "DRAFT") && (
                <button
                  type="button"
                  onClick={() => {
                    setOpenMoreInvoiceId(null);
                    void handlePayCash(inv);
                  }}
                  className="block w-full text-left px-3 py-1.5 text-xs text-zinc-200 hover:bg-white/10 cursor-pointer"
                >
                  Pay in Cash
                </button>
              )}
              {inv.status !== "DRAFT" && (
                <button
                  type="button"
                  aria-label={`Edit invoice ${inv.invoiceNumber}`}
                  onClick={() => {
                    setOpenMoreInvoiceId(null);
                    handleOpenEdit(inv);
                  }}
                  className="block w-full text-left px-3 py-1.5 text-xs text-zinc-200 hover:bg-white/10 cursor-pointer"
                >
                  Edit Invoice
                </button>
              )}
              {(isOpenStatus || inv.status === "DRAFT") && (
                <button
                  type="button"
                  aria-label={`Print invoice ${inv.invoiceNumber}`}
                  onClick={() => {
                    setOpenMoreInvoiceId(null);
                    setPreviewInvoice(inv);
                  }}
                  className="block w-full text-left px-3 py-1.5 text-xs text-zinc-200 hover:bg-white/10 cursor-pointer"
                >
                  Print / PDF
                </button>
              )}
              {isOpenStatus && (
                <>
                  <button
                    type="button"
                    onClick={() => {
                      setOpenMoreInvoiceId(null);
                      void handleIssueFullCreditMemo(inv);
                    }}
                    className="block w-full text-left px-3 py-1.5 text-xs text-zinc-200 hover:bg-white/10 cursor-pointer"
                  >
                    Credit Memo
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setOpenMoreInvoiceId(null);
                      void handleWriteOff(inv);
                    }}
                    className="block w-full text-left px-3 py-1.5 text-xs text-zinc-200 hover:bg-white/10 cursor-pointer"
                  >
                    Write Off Bad Debt
                  </button>
                </>
              )}
              {(inv.status === "PAID" || linkedTx) && (
                <button
                  type="button"
                  onClick={() => {
                    setOpenMoreInvoiceId(null);
                    void handleUnmatch(inv);
                  }}
                  className="block w-full text-left px-3 py-1.5 text-xs text-zinc-200 hover:bg-white/10 cursor-pointer"
                >
                  Unlink Payment
                </button>
              )}
              <div className="my-1 border-t border-white/10" />
              <button
                type="button"
                aria-label={`Delete invoice ${inv.invoiceNumber}`}
                onClick={() => {
                  setOpenMoreInvoiceId(null);
                  void handleDelete(inv);
                }}
                className="block w-full text-left px-3 py-1.5 text-xs text-red-400 hover:bg-red-500/10 cursor-pointer"
              >
                Delete Invoice
              </button>
            </div>,
            document.body
          )}
      </div>
    );
  };

  return (
    <>
      <Modal
        isOpen={isOpen}
        inline={inline}
        hideHeader={inline}
        onClose={onClose}
        title="Invoices & Client Receivables"
        maxWidth="4xl"
        suspended={suspended || Boolean(isEditorOpen || matchingInvoice || previewInvoice || inspectingInvoiceId !== null)}
      >
        <div className="space-y-4 text-xs">
          {/* COMPACT SUMMARY STRIP */}
          {summary && (
            <div className="grid grid-cols-1 min-[340px]:grid-cols-2 sm:grid-cols-4 gap-px bg-white/[0.08] rounded-xl border border-white/[0.08] overflow-hidden">
              <div className="cq-card bg-zinc-950/80 px-3 sm:px-4 py-2.5 sm:py-3 min-w-0">
                <div className="text-[11px] font-medium text-zinc-400">Total Invoiced</div>
                <div className="fluid-kpi-base font-semibold font-mono tabular-nums text-white mt-0.5 whitespace-nowrap">
                  {formatCurrency(summary.totalInvoiced)}
                </div>
              </div>
              <div className="cq-card bg-zinc-950/80 px-3 sm:px-4 py-2.5 sm:py-3 min-w-0">
                <div className="text-[11px] font-medium text-zinc-400">Unpaid</div>
                <div className="fluid-kpi-base font-semibold font-mono tabular-nums text-white mt-0.5 whitespace-nowrap">
                  {formatCurrency(summary.totalUnpaid)}
                </div>
              </div>
              <div className="cq-card bg-zinc-950/80 px-3 sm:px-4 py-2.5 sm:py-3 min-w-0">
                <div className="text-[11px] font-medium text-zinc-400">Collected</div>
                <div className="fluid-kpi-base font-semibold font-mono tabular-nums text-emerald-400 mt-0.5 whitespace-nowrap">
                  {formatCurrency(summary.totalPaid)}
                </div>
              </div>
              <div className="cq-card bg-zinc-950/80 px-3 sm:px-4 py-2.5 sm:py-3 min-w-0">
                <div className="text-[11px] font-medium text-zinc-400">Overdue</div>
                <div className={`fluid-kpi-base font-semibold font-mono tabular-nums mt-0.5 ${summary.overdueCount > 0 ? "text-red-400" : "text-zinc-200"}`}>
                  {summary.overdueCount}
                </div>
              </div>
            </div>
          )}

          {/* TOOLBAR: FILTERS, SEARCH, NEW INVOICE */}
          <div className="flex flex-wrap items-center justify-between gap-2.5">
            <div className="flex items-center gap-1.5 flex-wrap" role="group" aria-label="Invoice status filters">
              {[
                { id: "ALL", label: "All" },
                { id: "SENT", label: "Unpaid" },
                { id: "OVERDUE", label: "Overdue" },
                { id: "DRAFT", label: "Draft" },
                { id: "PAID", label: "Paid" },
              ].map((f) => {
                const count = summary?.statusCounts?.[f.id];
                return (
                  <button
                    key={f.id}
                    type="button"
                    aria-label={f.label}
                    aria-pressed={statusFilter === f.id}
                    onClick={() => {
                      setStatusFilter(f.id);
                      setCurrentPage(1);
                    }}
                    className={`px-3 py-1.5 rounded-lg text-xs border transition-colors cursor-pointer inline-flex items-center gap-1.5 ${
                      statusFilter === f.id
                        ? "bg-emerald-500/15 text-emerald-300 border-emerald-500/30 font-semibold"
                        : "text-zinc-300 border-white/[0.08] bg-zinc-950/40 hover:text-white hover:bg-white/[0.04] font-medium"
                    }`}
                  >
                    <span>{f.label}</span>
                    {count !== undefined && count > 0 && (
                      <span aria-hidden="true" className="text-[11px] font-mono opacity-75">
                        {count}
                      </span>
                    )}
                  </button>
                );
              })}

              <Select
                autoWidth
                aria-label="More status filters"
                value={secondaryStatusValue}
                onChange={(e) => {
                  setStatusFilter(e.target.value || "ALL");
                  setCurrentPage(1);
                }}
              >
                <option value="">More statuses…</option>
                <option value="PARTIALLY_PAID">Partial</option>
                <option value="WRITTEN_OFF">Written Off</option>
                <option value="VOID">Void</option>
              </Select>
            </div>

            <div className="flex items-center gap-2 flex-wrap w-full sm:w-auto">
              <div className="relative flex-1 min-w-[160px] sm:flex-initial sm:w-56">
                <Input
                  id="invoice-search"
                  type="text"
                  aria-label="Search client or invoice number"
                  placeholder="Search #, client, or amount..."
                  value={searchQuery}
                  onChange={(e) => {
                    setSearchQuery(e.target.value);
                    setCurrentPage(1);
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
                    aria-label="Clear invoice search"
                    onClick={() => setSearchQuery("")}
                    className="absolute right-2 top-1/2 -translate-y-1/2 text-zinc-400 hover:text-white text-xs cursor-pointer z-10"
                  >
                    ✕
                  </button>
                )}
              </div>

              <Button
                type="button"
                variant="primary"
                size="sm"
                glow
                onClick={handleOpenCreate}
              >
                + New Invoice
              </Button>
            </div>
          </div>

          {/* INVOICE LIST TABLE */}
          {isLoading ? (
            <div className="py-16 flex flex-col items-center justify-center text-zinc-400">
              <LoadingSpinner size="lg" color="text-emerald-400" className="mb-2" />
              <p className="text-xs">Loading invoices...</p>
            </div>
          ) : invoices.length === 0 ? (
            <div className="py-14 text-center border border-dashed border-white/10 rounded-xl bg-zinc-950/40">
              <p className="text-zinc-200 text-sm font-medium">No invoices found</p>
              <p className="text-zinc-400 text-xs mt-1">
                Create a client invoice and record payments when deposits arrive.
              </p>
              <Button
                type="button"
                variant="primary"
                size="sm"
                onClick={handleOpenCreate}
                className="mt-4"
              >
                + New Invoice
              </Button>
            </div>
          ) : (
            <div className="space-y-3">
              <DataTable
                columns={
                  [
                    {
                      key: "invoiceNumber",
                      label: "Invoice #",
                      sortable: true,
                      cellClassName: "font-mono font-semibold text-white whitespace-nowrap",
                      render: (inv) => inv.invoiceNumber,
                    },
                    {
                      key: "clientName",
                      label: "Client",
                      sortable: true,
                      render: (inv) => (
                        <>
                          <span className="font-medium text-white block">{inv.clientName}</span>
                          {inv.clientEmail && (
                            <span className="text-[11px] text-zinc-400 block">{inv.clientEmail}</span>
                          )}
                        </>
                      ),
                    },
                    {
                      key: "date",
                      label: "Due",
                      sortable: true,
                      cellClassName: "whitespace-nowrap",
                      render: (inv) => {
                        const isOverdue =
                          (inv.status === "OVERDUE" ||
                            (inv.dueDate && new Date(inv.dueDate).getTime() < asOfNow)) &&
                          inv.status !== "PAID" &&
                          inv.status !== "VOID" &&
                          inv.status !== "WRITTEN_OFF";
                        const daysOverdue = inv.dueDate
                          ? Math.max(
                              0,
                              Math.floor(
                                (asOfNow - new Date(inv.dueDate).getTime()) /
                                  (1000 * 60 * 60 * 24)
                              )
                            )
                          : 0;
                        return (
                          <>
                            <span className={isOverdue ? "text-red-400 font-medium block" : "text-zinc-200 block"}>
                              {formatDate(inv.dueDate)}
                              {isOverdue && daysOverdue > 0 ? ` · ${daysOverdue}d overdue` : ""}
                            </span>
                            <span className="text-[11px] text-zinc-500 block">
                              Issued {formatDate(inv.issueDate)}
                            </span>
                          </>
                        );
                      },
                    },
                    {
                      key: "amount",
                      label: "Amount",
                      sortable: true,
                      align: "right",
                      cellClassName: "font-mono tabular-nums whitespace-nowrap",
                      render: (inv) => {
                        const paidCents = toCents(inv.amountPaid);
                        const totalCents = toCents(inv.totalAmount);
                        const balanceDueCents =
                          inv.balanceDue !== undefined
                            ? toCents(inv.balanceDue)
                            : Math.max(0, totalCents - paidCents);
                        return (
                          <>
                            <div className="font-semibold text-white">{formatCurrency(inv.totalAmount)}</div>
                            {paidCents > 0 && inv.status !== "PAID" && (
                              <div className="text-[11px] text-zinc-400 font-normal">
                                Bal: {formatCurrency(fromCents(balanceDueCents))}
                              </div>
                            )}
                          </>
                        );
                      },
                    },
                    {
                      key: "status",
                      label: "Status",
                      sortable: true,
                      render: renderInvoiceStatusCell,
                    },
                    {
                      key: "actions",
                      label: "Actions",
                      align: "right",
                      cellClassName: "whitespace-nowrap",
                      render: renderInvoiceActions,
                    },
                  ] satisfies DataTableColumn<Invoice>[]
                }
                data={pageInvoices}
                rowKey={(inv) => inv.id}
                onRowClick={(inv) => setInspectingInvoiceId(inv.id)}
                rowTitle={() => "Click row to inspect invoice details and journal entries"}
                mobileCardRender={(inv) => {
                  const paidCents = toCents(inv.amountPaid);
                  const totalCents = toCents(inv.totalAmount);
                  const balanceDueCents =
                    inv.balanceDue !== undefined
                      ? toCents(inv.balanceDue)
                      : Math.max(0, totalCents - paidCents);
                  const isOverdue =
                    (inv.status === "OVERDUE" ||
                      (inv.dueDate && new Date(inv.dueDate).getTime() < asOfNow)) &&
                    inv.status !== "PAID" &&
                    inv.status !== "VOID" &&
                    inv.status !== "WRITTEN_OFF";
                  const daysOverdue = inv.dueDate
                    ? Math.max(
                        0,
                        Math.floor((asOfNow - new Date(inv.dueDate).getTime()) / (1000 * 60 * 60 * 24))
                      )
                    : 0;
                  return (
                    <div
                      onClick={() => setInspectingInvoiceId(inv.id)}
                      title="Click row to inspect invoice details and journal entries"
                      className="p-3.5 space-y-2.5 text-xs cursor-pointer hover:bg-white/[0.03] transition-colors"
                    >
                      <div className="flex items-start justify-between gap-2.5">
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-2 flex-wrap">
                            <span className="font-mono font-semibold text-white">
                              {inv.invoiceNumber}
                            </span>
                            {renderInvoiceStatusCell(inv)}
                          </div>
                          <div className="font-medium text-white mt-1 break-words">{inv.clientName}</div>
                          {inv.clientEmail && (
                            <div className="text-[11px] text-zinc-400 break-words">{inv.clientEmail}</div>
                          )}
                          <div className="text-[11px] mt-1 flex flex-wrap gap-x-2 gap-y-0.5">
                            <span className={isOverdue ? "text-red-400 font-medium" : "text-zinc-300"}>
                              Due {formatDate(inv.dueDate)}
                              {isOverdue && daysOverdue > 0 ? ` · ${daysOverdue}d overdue` : ""}
                            </span>
                            <span className="text-zinc-500">Issued {formatDate(inv.issueDate)}</span>
                          </div>
                        </div>
                        <div className="text-right font-mono tabular-nums shrink-0">
                          <div className="font-semibold text-white whitespace-nowrap">
                            {formatCurrency(inv.totalAmount)}
                          </div>
                          {paidCents > 0 && inv.status !== "PAID" && (
                            <div className="text-[11px] text-zinc-400 whitespace-nowrap">
                              Bal: {formatCurrency(fromCents(balanceDueCents))}
                            </div>
                          )}
                        </div>
                      </div>
                      <div className="flex justify-end pt-1.5 border-t border-white/[0.06]">
                        {renderInvoiceActions(inv)}
                      </div>
                    </div>
                  );
                }}
                sortField={sortField}
                sortDirection={sortDirection}
                onSort={(field) => handleSort(field as InvoiceSortField)}
              />
              <Pagination
                currentPage={safePage}
                totalPages={totalPages}
                onPageChange={setCurrentPage}
              />
            </div>
          )}
        </div>
      </Modal>

      <InvoiceEditorModal
        isOpen={isEditorOpen}
        editingId={editingId}
        customers={customers}
        customerId={customerId}
        onSelectCustomer={(c) => {
          if (!c) {
            setCustomerId(null);
            return;
          }
          setCustomerId(c.id);
          setClientName(c.name);
          if (c.email) setClientEmail(c.email);
          if (c.billingAddress) setClientAddress(c.billingAddress);
          if (c.defaultTerms) setPaymentTerms(c.defaultTerms);
        }}
        clientName={clientName}
        onChangeClientName={setClientName}
        clientEmail={clientEmail}
        onChangeClientEmail={setClientEmail}
        clientAddress={clientAddress}
        onChangeClientAddress={setClientAddress}
        invoiceNumber={invoiceNumber}
        onChangeInvoiceNumber={setInvoiceNumber}
        paymentTerms={paymentTerms}
        onChangePaymentTerms={setPaymentTerms}
        issueDate={issueDate}
        onChangeIssueDate={setIssueDate}
        dueDate={dueDate}
        onChangeDueDate={setDueDate}
        categoryAccountId={categoryAccountId}
        onChangeCategoryAccountId={setCategoryAccountId}
        groupedRevenueAccounts={groupedRevenueAccounts}
        status={status}
        onChangeStatus={setStatus}
        lineItems={lineItems}
        onLineItemChange={handleLineItemChange}
        onAddLineItem={handleAddLineItem}
        onRemoveLineItem={handleRemoveLineItem}
        notes={notes}
        onChangeNotes={setNotes}
        taxRate={taxRate}
        onChangeTaxRate={setTaxRate}
        isSaving={isSaving}
        onSave={handleSaveInvoice}
        onClose={() => setIsEditorOpen(false)}
      />

      <InvoiceMatchPaymentModal
        invoice={matchingInvoice}
        candidates={candidates}
        isLoading={isLoadingCandidates}
        isMatching={isMatching}
        onConfirmMatch={handleConfirmMatchPayment}
        onPayCash={handlePayCash}
        onClose={() => setMatchingInvoice(null)}
      />

      <InvoicePrintModal
        invoice={previewInvoice}
        companyName={companyName}
        companyIcon={companyIcon}
        companyEmail={companyEmail}
        companyPhone={companyPhone}
        companyAddress={companyAddress}
        onClose={() => setPreviewInvoice(null)}
      />

      <DetailDrawer
        type={inspectingInvoiceId ? "invoice" : null}
        id={inspectingInvoiceId}
        onClose={() => {
          setInspectingInvoiceId(null);
          void loadInvoices();
          if (onInvoicesUpdated) onInvoicesUpdated();
        }}
        onEditInvoice={(inv) => {
          setInspectingInvoiceId(null);
          handleOpenEdit(inv);
        }}
        onPrintInvoice={(inv) => {
          setInspectingInvoiceId(null);
          setPreviewInvoice(inv);
        }}
      />

      {/* Credit Memo / Bad Debt Write-Off Modal */}
      <Modal
        isOpen={Boolean(adjustmentModal)}
        onClose={() => {
          if (!isMatching) setAdjustmentModal(null);
        }}
        title={
          adjustmentModal?.mode === "write_off"
            ? `Write Off Bad Debt — ${adjustmentModal.invoice.invoiceNumber}`
            : `Issue Credit Memo — ${adjustmentModal?.invoice.invoiceNumber || ""}`
        }
        maxWidth="md"
        footer={
          <div className="flex items-center justify-end gap-2">
            <Button variant="ghost" onClick={() => setAdjustmentModal(null)} disabled={isMatching}>
              Cancel
            </Button>
            <Button
              variant={adjustmentModal?.mode === "write_off" ? "danger" : "primary"}
              isLoading={isMatching}
              onClick={() => void handleSubmitAdjustment()}
            >
              {adjustmentModal?.mode === "write_off" ? "Write Off Bad Debt" : "Issue Credit Memo"}
            </Button>
          </div>
        }
      >
        {adjustmentModal && (
          <div className="space-y-3 text-xs text-zinc-300">
            <p>
              {adjustmentModal.mode === "write_off"
                ? `Write off up to ${formatCurrency(adjustmentModal.invoice.balanceDue ?? adjustmentModal.invoice.totalAmount)} from A/R to Allowance for Doubtful Accounts (1150).`
                : `Apply a partial or full credit memo (DR 4090 Returns & Allowances / CR 1100 A/R) for ${adjustmentModal.invoice.clientName}.`}
            </p>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <Input
                label="Amount ($)"
                type="number"
                step="0.01"
                min="0.01"
                value={adjAmount}
                onChange={(e) => setAdjAmount(e.target.value)}
              />
              <Input
                label={adjustmentModal.mode === "write_off" ? "Write-Off Date" : "Credit Date"}
                type="date"
                value={adjDate}
                onChange={(e) => setAdjDate(e.target.value)}
              />
            </div>
            <Input
              label="Reason"
              type="text"
              value={adjReason}
              onChange={(e) => setAdjReason(e.target.value)}
            />
          </div>
        )}
      </Modal>

      {/* Multi-Payment Unmatch Modal */}
      <Modal
        isOpen={Boolean(unmatchMultiInvoice)}
        onClose={() => {
          if (!isMatching) setUnmatchMultiInvoice(null);
        }}
        title={`Unmatch Payments — ${unmatchMultiInvoice?.invoiceNumber || ""}`}
        maxWidth="lg"
        footer={
          <div className="flex items-center justify-between gap-2 w-full">
            <Button
              variant="danger"
              size="sm"
              isLoading={isMatching}
              onClick={async () => {
                if (!unmatchMultiInvoice) return;
                setIsMatching(true);
                try {
                  await unmatchInvoicePayment(unmatchMultiInvoice.id, { unmatchAll: true });
                  setUnmatchMultiInvoice(null);
                  await loadInvoices();
                  if (onInvoicesUpdated) onInvoicesUpdated();
                } catch (err: unknown) {
                  await alert({
                    title: "Error",
                    message: getErrMessage(err, "Failed to unmatch all payments."),
                    variant: "danger",
                  });
                } finally {
                  setIsMatching(false);
                }
              }}
            >
              Unmatch All
            </Button>
            <Button variant="ghost" onClick={() => setUnmatchMultiInvoice(null)} disabled={isMatching}>
              Close
            </Button>
          </div>
        }
      >
        {unmatchMultiInvoice && (
          <div className="space-y-2 text-xs">
            {(unmatchMultiInvoice.payments || []).map((pmt) => (
              <div
                key={pmt.id}
                className="flex items-center justify-between gap-3 px-3 py-2.5 rounded-lg bg-white/[0.03] border border-white/10"
              >
                <div className="flex flex-wrap items-center gap-2.5">
                  <span className="font-mono text-zinc-300">{formatDate(pmt.paidDate)}</span>
                  <Badge variant="neutral" size="sm">
                    {pmt.paymentMethod}
                  </Badge>
                  <span className="font-mono font-semibold text-white">
                    {formatCurrency(pmt.grossAmount)}
                  </span>
                </div>
                <Button
                  variant="danger"
                  size="sm"
                  isLoading={isMatching}
                  onClick={async () => {
                    setIsMatching(true);
                    try {
                      const res = await unmatchInvoicePayment(unmatchMultiInvoice.id, {
                        paymentId: pmt.id,
                      });
                      await loadInvoices();
                      if (onInvoicesUpdated) onInvoicesUpdated();
                      if ((res.invoice?.payments?.length ?? 0) === 0) {
                        setUnmatchMultiInvoice(null);
                      } else {
                        setUnmatchMultiInvoice(res.invoice);
                      }
                    } catch (err: unknown) {
                      await alert({
                        title: "Error",
                        message: getErrMessage(err, "Failed to unmatch payment."),
                        variant: "danger",
                      });
                    } finally {
                      setIsMatching(false);
                    }
                  }}
                >
                  Unmatch
                </Button>
              </div>
            ))}
          </div>
        )}
      </Modal>
    </>
  );
}
