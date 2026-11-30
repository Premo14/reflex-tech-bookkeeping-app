import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen,
 } from "@testing-library/react";

import "@testing-library/jest-dom/vitest";

import { VendorSpendTab } from "@/components/reports/VendorSpendTab";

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

describe("VendorSpendTab", () => {
beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.updateSettings.mockResolvedValue();
  });
it("displays 1099-NEC Eligible vs 1099-K Excluded and W-9 / Corp Exempt badges in VendorSpendTab", () => {
    render(
      <VendorSpendTab
        isLoading={false}
        report={{
          startDate: "2026-01-01",
          endDate: "2026-12-31",
          totalSpend: 3900,
          totalVendors: 2,
          top5Percent: 100,
          contractorsOver600: 2,
          contractorsOver600Nec: 1,
          total1099Spend: 3900,
          total1099NecSpend: 1000,
          total1099KSpend: 900,
          vendors: [
            {
              vendorName: "Jane Freelancer",
              totalSpend: 1900,
              nonCardSpend: 1000,
              cardSpend: 900,
              transactionCount: 2,
              averageSpend: 950,
              percentOfTotal: 48.7,
              primaryCategoryCode: "5120",
              primaryCategoryName: "Contract Labor",
              lastDate: "2026-04-02",
              requires1099: true,
              requires1099Nec: true,
              reportable1099Nec: true,
              w9Status: "ON_FILE",
              isCorpExempt: false,
            },
            {
              vendorName: "TechAgency SCorp",
              totalSpend: 2000,
              nonCardSpend: 2000,
              cardSpend: 0,
              transactionCount: 1,
              averageSpend: 2000,
              percentOfTotal: 51.3,
              primaryCategoryCode: "5120",
              primaryCategoryName: "Contract Labor",
              lastDate: "2026-04-03",
              requires1099: true,
              requires1099Nec: true,
              reportable1099Nec: false,
              w9Status: "EXEMPT",
              isCorpExempt: true,
            },
          ],
        }}
      />
    );

    expect(screen.getByText("1099-NEC")).toBeInTheDocument();
    expect(screen.getByText("Corp Exempt")).toBeInTheDocument();
    expect(screen.getByText("W-9: ON_FILE")).toBeInTheDocument();
    expect(screen.getByText("W-9: EXEMPT")).toBeInTheDocument();
  })
})
