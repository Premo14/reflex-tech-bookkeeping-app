import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";
import AppSettingsModal from "@/components/AppSettingsModal";

import { ConfirmationProvider } from "@/components/ui/ConfirmDialog";
import * as api from "@/services/api";

vi.mock("@/services/api", () => ({
  updateSettings: vi.fn(),
  browseHostDirectories: vi.fn(),
  getSystemBackupDownloadUrl: vi.fn(() => "/api/system/backup/export"),
  restoreSystemBackup: vi.fn(),
  getRules: vi.fn().mockResolvedValue({ rules: [] }),
  getRuleSuggestions: vi.fn().mockResolvedValue({ suggestions: [] }),
}));

const mockedApi = vi.mocked(api);

describe("AppSettingsModal", () => {
beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.updateSettings.mockResolvedValue();
  });
it("allows configuring Entity Classification (1065/1120-S/1120/Schedule C) and Tax Accounting Method in AppSettingsModal", async () => {
    const user = userEvent.setup();
    render(
      <ConfirmationProvider>
        <AppSettingsModal
          isOpen={true}
          onClose={vi.fn()}
          settings={{ CompanyName: "Reflex Client LLC", EntityType: "SOLE_PROP", TaxAccountingMethod: "CASH" }}
          refreshSettings={vi.fn()}
        />
      </ConfirmationProvider>
    );

    const entitySelect = await screen.findByLabelText(/Tax Entity Classification/i);
    await user.selectOptions(entitySelect, "S_CORP");
    const methodSelect = screen.getByLabelText(/Tax Return Accounting Method/i);
    await user.selectOptions(methodSelect, "ACCRUAL");
    await user.click(screen.getByRole("button", { name: /Save Entity Profile/i }));

    await waitFor(() => {
      expect(mockedApi.updateSettings).toHaveBeenCalledWith("EntityType", "S_CORP");
      expect(mockedApi.updateSettings).toHaveBeenCalledWith("TaxAccountingMethod", "ACCRUAL");
    });
  })
})
