const VALID_SUFFIX_RE = /^[A-Z0-9]+(-[A-Z0-9]+)*$/;

export function normalizeInvoiceNumber(raw: string): { value: string; error: string | null } {
  const trimmed = raw.trim();
  if (!trimmed) {
    return { value: "", error: null };
  }

  let cleaned = trimmed.toUpperCase().replace(/^#+/, "").trim();
  cleaned = cleaned.replace(/[\s_/]+/g, "-").replace(/-+/g, "-");

  if (!cleaned || cleaned === "INV" || cleaned === "INV-") {
    return {
      value: cleaned || trimmed.toUpperCase(),
      error: "Invoice number must follow INV-{number} format (e.g. INV-2026-001).",
    };
  }

  while (cleaned.startsWith("INV-")) {
    cleaned = cleaned.slice(4);
  }
  cleaned = cleaned.replace(/^-+|-+$/g, "");

  if (!cleaned || !VALID_SUFFIX_RE.test(cleaned) || `INV-${cleaned}`.length > 50) {
    return {
      value: trimmed.toUpperCase(),
      error: "Invoice number must follow INV-{number} format (e.g. INV-2026-001).",
    };
  }

  return { value: `INV-${cleaned}`, error: null };
}
