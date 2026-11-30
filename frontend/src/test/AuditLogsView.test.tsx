import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import AuditLogsView from "../components/AuditLogsView";
import { ConfirmationProvider } from "../components/ui/ConfirmDialog";
import * as api from "../services/api";

vi.mock("../utils/useLiveSync", () => ({
  useLiveEvent: vi.fn(),
}));

vi.mock("../utils/useAIStatus", () => ({
  useAIStatus: () => ({
    aiStatus: { phase: "ready", extracting: 0, queued: 0, models: [] },
    refreshAIStatus: vi.fn(),
  }),
}));

describe("AuditLogsView", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("renders audit log entries, supports undo on eligible items, filters by outcome, and inspects detail payloads", async () => {
    const getListSpy = vi.spyOn(api, "getActivityAuditLogs").mockResolvedValue({
      items: [
        {
          id: 101,
          action: "DELETE",
          category: "EXPENSES",
          entityType: "expense",
          entityId: "42",
          summary: "Deleted expense #42",
          method: "DELETE",
          path: "/api/expenses/42",
          routePattern: "/api/expenses/:id",
          statusCode: 200,
          outcome: "SUCCESS",
          durationMs: 14,
          actor: "User",
          ipAddress: "127.0.0.1",
          undoable: true,
          undoStrategy: "RESTORE_BEFORE_STATE",
          createdAt: "2026-11-25T16:00:00Z",
        },
        {
          id: 100,
          action: "UPDATE",
          category: "TRANSACTIONS",
          entityType: "transaction",
          entityId: "17",
          summary: "Updated bank transaction #17 — failed (403: period locked)",
          method: "PATCH",
          path: "/api/transactions/17",
          routePattern: "/api/transactions/:id",
          statusCode: 403,
          outcome: "FAILED",
          durationMs: 5,
          actor: "User",
          ipAddress: "127.0.0.1",
          undoable: false,
          createdAt: "2026-11-25T15:55:00Z",
        },
        {
          id: 99,
          action: "CREATE",
          category: "ACCOUNTS",
          entityType: "account",
          entityId: "5",
          summary: "Created chart account #5",
          method: "POST",
          path: "/api/accounts",
          routePattern: "/api/accounts",
          statusCode: 201,
          outcome: "SUCCESS",
          durationMs: 9,
          actor: "User",
          ipAddress: "127.0.0.1",
          undoable: true,
          undoStrategy: "DELETE_CREATED",
          undoneAt: "2026-11-25T15:58:00Z",
          createdAt: "2026-11-25T15:50:00Z",
        },
      ],
      total: 3,
      page: 1,
      limit: 50,
      totalPages: 1,
      categories: ["ACCOUNTS", "EXPENSES", "TRANSACTIONS"],
      actions: ["CREATE", "DELETE", "UPDATE"],
    });

    const getDetailSpy = vi.spyOn(api, "getActivityAuditLogDetail").mockResolvedValue({
      id: 101,
      action: "DELETE",
      category: "EXPENSES",
      entityType: "expense",
      entityId: "42",
      summary: "Deleted expense #42",
      method: "DELETE",
      path: "/api/expenses/42",
      routePattern: "/api/expenses/:id",
      statusCode: 200,
      outcome: "SUCCESS",
      durationMs: 14,
      actor: "User",
      ipAddress: "127.0.0.1",
      undoable: true,
      undoStrategy: "RESTORE_BEFORE_STATE",
      beforeSnapshotJson: '{"expense":{"id":42,"vendor":"Acme"}}',
      requestBody: '{"reason":"duplicate"}',
      responseBody: '{"deleted":true}',
      metadataJson: '{"source":"ui"}',
      createdAt: "2026-11-25T16:00:00Z",
    });

    const undoSpy = vi.spyOn(api, "undoActivityAuditLog").mockResolvedValue({
      status: "undone",
      auditLogId: 101,
      undoneAt: "2026-11-25T16:05:00Z",
      message: "Reverted: Deleted expense #42",
    });

    render(
      <ConfirmationProvider>
        <AuditLogsView />
      </ConfirmationProvider>
    );

    await waitFor(() => {
      expect(screen.getByText("Deleted expense #42")).toBeInTheDocument();
    });
    expect(screen.getByText("Updated bank transaction #17 — failed (403: period locked)")).toBeInTheDocument();
    expect(screen.getByText("Undone")).toBeInTheDocument();

    // Refresh & Export buttons should not be on AuditLogsView, while Reset Filters is persistent
    expect(screen.queryByRole("button", { name: "Refresh" })).not.toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /Export CSV/i })).not.toBeInTheDocument();
    const resetBtn = screen.getByRole("button", { name: "Reset Filters" });
    expect(resetBtn).toBeDisabled();

    // Only one row (id=101) is eligible for Undo (id=100 failed, id=99 already undone)
    const undoButtons = screen.getAllByRole("button", { name: "Undo" });
    expect(undoButtons).toHaveLength(1);
    fireEvent.click(undoButtons[0]);

    // Confirm Undo dialog
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "Undo Action" })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole("button", { name: "Undo Action" }));

    await waitFor(() => {
      expect(undoSpy).toHaveBeenCalledWith(101);
      expect(screen.getByText("Reverted: Deleted expense #42")).toBeInTheDocument();
    });

    // Two-way sorting on Audit Logs headers (ascending -> descending -> back to Timestamp desc)
    const actionHeader = screen.getByRole("columnheader", { name: "Action" });
    fireEvent.click(actionHeader.querySelector("button") as HTMLButtonElement);
    expect(actionHeader).toHaveAttribute("aria-sort", "ascending");
    fireEvent.click(actionHeader.querySelector("button") as HTMLButtonElement);
    expect(actionHeader).toHaveAttribute("aria-sort", "descending");
    const tsHeader = screen.getByRole("columnheader", { name: "Timestamp" });
    fireEvent.click(tsHeader.querySelector("button") as HTMLButtonElement);
    expect(tsHeader).toHaveAttribute("aria-sort", "descending");

    // Filter by Failed outcome -> Reset Filters becomes enabled
    fireEvent.click(screen.getByRole("button", { name: "Failed" }));
    expect(resetBtn).toBeEnabled();
    await waitFor(() => {
      expect(getListSpy).toHaveBeenLastCalledWith(
        expect.objectContaining({ outcome: "FAILED", page: 1 })
      );
    });

    // Click Details to inspect payloads & Before Snapshot
    const detailButtons = screen.getAllByRole("button", { name: "Details" });
    fireEvent.click(detailButtons[0]);

    await waitFor(() => {
      expect(getDetailSpy).toHaveBeenCalledWith(101);
      expect(screen.getByText(/"reason": "duplicate"/)).toBeInTheDocument();
      expect(screen.getByText(/"deleted": true/)).toBeInTheDocument();
      expect(screen.getByText(/"vendor": "Acme"/)).toBeInTheDocument();
    });
  });

  it("switches to Database Snapshots tab, creates a manual snapshot, and updates schedule", async () => {
    vi.spyOn(api, "getActivityAuditLogs").mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      limit: 50,
      totalPages: 1,
      categories: [],
      actions: [],
    });

    vi.spyOn(api, "getDatabaseSnapshots").mockResolvedValue({
      items: [
        {
          id: 7,
          label: "Scheduled Snapshot",
          triggerType: "SCHEDULED",
          version: "2.2.0",
          sizeBytes: 2048,
          uncompressedBytes: 8192,
          recordCount: 150,
          countsJson: "{}",
          createdAt: "2026-11-25T12:00:00Z",
        },
      ],
      config: { intervalHours: 6, retentionCount: 24 },
      nextScheduledAt: "2026-11-25T18:00:00Z",
    });

    const createSnapSpy = vi.spyOn(api, "createDatabaseSnapshot").mockResolvedValue({
      id: 8,
      label: "Before Audit",
      triggerType: "MANUAL",
      version: "2.2.0",
      sizeBytes: 2100,
      uncompressedBytes: 8400,
      recordCount: 151,
      countsJson: "{}",
      createdAt: "2026-11-25T17:00:00Z",
    });

    const saveConfigSpy = vi.spyOn(api, "updateSnapshotConfig").mockResolvedValue({
      intervalHours: 6,
      retentionCount: 24,
    });

    const restoreSpy = vi.spyOn(api, "restoreDatabaseSnapshot").mockResolvedValue({
      status: "success",
      restoredSnapshotId: 7,
      safetySnapshotId: 9,
    });

    render(
      <ConfirmationProvider>
        <AuditLogsView />
      </ConfirmationProvider>
    );

    fireEvent.click(screen.getByRole("tab", { name: "Database Snapshots" }));

    await waitFor(() => {
      expect(screen.getByText("Scheduled Snapshot")).toBeInTheDocument();
    });

    fireEvent.change(screen.getByLabelText("Snapshot label"), { target: { value: "Before Audit" } });
    fireEvent.click(screen.getByRole("button", { name: "Take Snapshot Now" }));

    await waitFor(() => {
      expect(createSnapSpy).toHaveBeenCalledWith("Before Audit");
    });

    fireEvent.click(screen.getByRole("button", { name: "Save Schedule" }));
    await waitFor(() => {
      expect(saveConfigSpy).toHaveBeenCalledWith({ intervalHours: 6, retentionCount: 24 });
    });

    fireEvent.click(screen.getByRole("button", { name: "Restore" }));
    await waitFor(() => {
      expect(screen.getByRole("button", { name: "Restore Snapshot" })).toBeInTheDocument();
    });
    fireEvent.click(screen.getByRole("button", { name: "Restore Snapshot" }));

    await waitFor(() => {
      expect(restoreSpy).toHaveBeenCalledWith(7);
      expect(screen.getByText(/Safety snapshot #9 saved/)).toBeInTheDocument();
    });
  });
});
