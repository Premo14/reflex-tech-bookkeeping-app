import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen,
 } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import "@testing-library/jest-dom/vitest";

import { TaxSummaryTab } from "@/components/reports/TaxSummaryTab";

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

describe("TaxSummaryTab", () => {
beforeEach(() => {
    vi.clearAllMocks();
    mockedApi.updateSettings.mockResolvedValue();
  });
it("renders TaxSummaryTab with Form 1120-S mapping, Schedule M-1 Book-to-Tax Bridge & Schedule L", async () => {
    const user = userEvent.setup();
    const onEntityChange = vi.fn();
    const onDownload = vi.fn();
    render(
      <TaxSummaryTab
        report={{
          year: 2026,
          startDate: "2026-01-01",
          endDate: "2026-12-31",
          companyName: "Reflex Client LLC",
          entityType: "S_CORP",
          taxAccountingMethod: "CASH",
          formCode: "Form 1120-S",
          formTitle: "IRS Form 1120-S — U.S. Income Tax Return for an S Corporation",
          grossReceipts: 50000,
          returnsAndAllowances: 0,
          netReceipts: 50000,
          costOfGoodsSold: 0,
          grossProfit: 50000,
          otherIncome: 0,
          totalIncome: 50000,
          totalDeductionsGross: 10400,
          totalDeductionsTax: 15900,
          taxBasisOrdinaryNet: 34100,
          estimatedQbiDeduction: 6820,
          estimatedTaxLiability: 0,
          incomeLines: [{ formLine: "Line 1a", lineTitle: "Gross receipts", accountCodes: ["4010"], grossAmount: 50000, deductiblePercent: 100, allowableDeduction: 50000, section: "INCOME" }],
          deductionLines: [{ formLine: "Line 14", lineTitle: "Depreciation (Form 4562)", accountCodes: ["5720"], grossAmount: 300, deductiblePercent: 100, allowableDeduction: 6000, section: "DEDUCTION" }],
          scheduleM1: {
            bookNetIncomeGaap: 44300,
            taxBasisGlNetIncome: 39600,
            bookDepreciation: 300,
            taxDepreciation: 6000,
            nondeductibleMeals: 200,
            depreciationTiming: -5700,
            cashVsAccrualDelta: -5000,
            totalM1Adjustments: -10500,
            estimatedTaxableIncome: 33800,
            reconciliationVariance: 0,
            adjustments: [
              { key: "NONDEDUCTIBLE_MEALS", label: "50% Nondeductible Meals (IRC §274)", category: "PERMANENT_ADDITION", amount: 200, description: "Half meals added back" },
              { key: "DEPRECIATION_BOOK_VS_TAX", label: "Book vs. Tax Depreciation (MACRS / §179)", category: "TIMING_DEPRECIATION", amount: -5700, description: "§179 excess over book" },
            ],
          },
          scheduleL: {
            basis: "CASH",
            asOfDate: "2026-12-31",
            totalAssets: 80000,
            totalLiabilities: 12000,
            totalEquity: 68000,
            isBalanced: true,
          },
        }}
        isLoading={false}
        taxYear={2026}
        taxYearOptions={[2026, 2025]}
        entityType="S_CORP"
        taxMethod="CASH"
        onTaxYearChange={vi.fn()}
        onEntityTypeChange={onEntityChange}
        onTaxMethodChange={vi.fn()}
        onDownloadTaxPack={onDownload}
      />
    );

    expect(screen.getByText(/IRS Form 1120-S/i)).toBeInTheDocument();
    expect(screen.getByText(/Variance: \$0\.00/i)).toBeInTheDocument();
    expect(screen.getByText(/Sch L Balanced/i)).toBeInTheDocument();

    await user.click(screen.getByLabelText(/Entity Form/i));
    await user.click(await screen.findByRole("option", { name: /C-Corp \(Form 1120\)/i }));
    expect(onEntityChange).toHaveBeenCalledWith("C_CORP");

    await user.click(screen.getByRole("button", { name: /1-Click CPA Audit Vault/i }));
    expect(onDownload).toHaveBeenCalledTimes(1);
  })
})
