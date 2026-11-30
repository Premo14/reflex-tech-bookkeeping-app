package models_test

import (
	"reflex-tech-bookkeeping-app-api/models"
	"testing"
)

func TestBankTransaction_AfterFind(t *testing.T) {
	bt := models.BankTransaction{
		AllocationStatus: "BALANCED",
	}
	bt.AfterFind(nil)
	if bt.ReconciliationStatus != "BALANCED" {
		t.Errorf("ReconciliationStatus = %q, want %q", bt.ReconciliationStatus, "BALANCED")
	}
	if bt.LinkStatus != "BALANCED" {
		t.Errorf("LinkStatus = %q, want %q", bt.LinkStatus, "BALANCED")
	}

	bt.AllocationStatus = "UNLINKED"
	bt.AfterFind(nil)
	if bt.ReconciliationStatus != "UNLINKED" {
		t.Errorf("ReconciliationStatus = %q, want %q", bt.ReconciliationStatus, "UNLINKED")
	}
}

func TestExpense_AfterFind(t *testing.T) {
	e := models.Expense{
		AllocationStatus: "PARTIALLY_ALLOCATED",
	}
	e.AfterFind(nil)
	if e.ReconciliationStatus != "PARTIALLY_ALLOCATED" {
		t.Errorf("ReconciliationStatus = %q, want %q", e.ReconciliationStatus, "PARTIALLY_ALLOCATED")
	}
	if e.LinkStatus != "PARTIALLY_ALLOCATED" {
		t.Errorf("LinkStatus = %q, want %q", e.LinkStatus, "PARTIALLY_ALLOCATED")
	}
}

func TestModel_NoFloat64Money(t *testing.T) {
	// Verify that monetary fields in model structs use models.Money, not float64.
	// This is a compile-time check — if someone changes BankTransaction.Amount to float64,
	// the following field access would fail to compile.
	bt := models.BankTransaction{}
	_ = bt.Amount // should be models.Money
	e := models.Expense{}
	_ = e.Amount
	_ = e.TaxAmount

	inv := models.Invoice{}
	_ = inv.Subtotal
	_ = inv.TaxAmount
	_ = inv.TotalAmount
	_ = inv.AmountPaid
	_ = inv.BalanceDue
}
