import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";
import { RecordAuditHistoryPanel } from "@/components/detail-drawer/RecordAuditHistoryPanel";
import * as api from "@/services/api";

vi.mock("@/services/api", () => ({
  getRecordAuditHistory: vi.fn(),
}));

const mockedApi = vi.mocked(api);

describe("RecordAuditHistoryPanel", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.getRecordAuditHistory.mockResolvedValue({
      entityType: "expense",
      entityId: 42,
      activityLogs: [
        {
          id: 10,
          action: "UPDATE",
          category: "EXPENSES",
          entityType: "expense",
          entityId: "42",
          summary: "Updated expense vendor and amount",
          method: "PATCH",
          path: "/api/expenses/42",
          routePattern: "/api/expenses/:id",
          statusCode: 200,
          outcome: "SUCCESS",
          durationMs: 12,
          actor: "Owner",
          ipAddress: "127.0.0.1",
          metadataJson: JSON.stringify({ reason: "Corrected receipt OCR typo" }),
          beforeSnapshotJson: JSON.stringify({ vendor: "Stples", amount: 50 }),
          requestBody: JSON.stringify({ vendor: "Staples", amount: 54.2 }),
          undoable: true,
          createdAt: "2026-06-15T12:00:00Z",
        },
      ],
      itemLogs: [
        {
          id: 5,
          itemType: "expense",
          itemId: 42,
          action: "RECONCILED_OVERRIDE",
          reason: "Reclassified paper supplies after CPA review",
          note: "Audited override",
          createdAt: "2026-06-16T09:30:00Z",
        },
      ],
    });
  });

  it("renders AI extraction vs user override diff and chronological audit reason notes on expand", async () => {
    const user = userEvent.setup();

    render(
      <RecordAuditHistoryPanel
        entityType="expense"
        entityId={42}
        receipts={[
          {
            id: 1,
            documentUri: "/uploads/r1.jpg",
            fileExt: ".jpg",
            createdAt: "2026-06-15T10:00:00Z",
            confidenceScore: 0.87,
            rawExtractedJson: JSON.stringify({
              vendor: "Stples",
              amount: 50,
              taxAmount: 4.2,
              date: "2026-06-15",
            }),
          },
        ]}
        currentRecord={{
          vendor: "Staples",
          amount: 54.2,
          taxAmount: 4.2,
          date: "2026-06-15",
        }}
      />
    );

    expect(screen.getByText(/2 AI Overrides/i)).toBeInTheDocument();
    expect(mockedApi.getRecordAuditHistory).not.toHaveBeenCalled();

    await user.click(screen.getByRole("button", { name: /Audit History & AI Overrides/i }));

    await waitFor(() =>
      expect(mockedApi.getRecordAuditHistory).toHaveBeenCalledWith("expense", 42)
    );

    expect(await screen.findByText("Confidence 87%")).toBeInTheDocument();
    expect(screen.getAllByText("Stples").length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText("Staples").length).toBeGreaterThanOrEqual(1);
    expect(screen.getAllByText("User Override").length).toBeGreaterThanOrEqual(1);
    expect(screen.getByText(/Corrected receipt OCR typo/)).toBeInTheDocument();
    expect(screen.getByText(/Reclassified paper supplies after CPA review/)).toBeInTheDocument();
  });
});
