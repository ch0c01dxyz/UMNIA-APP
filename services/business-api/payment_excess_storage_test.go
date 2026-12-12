package main

import (
	"strings"
	"testing"
)

func TestPaymentExcessStorage(t *testing.T) {
	env := setupPayments(t)
	draft, fact, _ := seedPaymentChain(t, env, "SKU-EXCESS", "excess")
	db := testDB(t)
	const propose = `INSERT INTO rental_payment_proposals
        (workspace_id,rental_contract_id,rental_agreed_price_id,client_request_id,amount_minor,currency,method,proposed_by,proposed_at,tendered_minor,excess_action)
        VALUES ($1,$2,$3,'allocation',20000,'IDR',$4,$5,now(),$6,$7) RETURNING id`
	for _, tc := range []struct {
		method           string
		received, action any
	}{
		{"transfer", 40000, "change"}, {"cash", 20000, "deposit"}, {"cash", 40000, nil}, {"cash", nil, "change"}, {"cash", 40000, "other"},
	} {
		tx := tenantTx(t, db, env.wsA, env.ownerID)
		_, err := tx.Exec(propose, env.wsA, draft, fact, tc.method, env.ownerID, tc.received, tc.action)
		_ = tx.Rollback()
		if err == nil || !strings.Contains(err.Error(), "23514") {
			t.Fatalf("invalid allocation (%v): want check violation, got %v", tc, err)
		}
	}
	var proposal string
	tx := tenantTx(t, db, env.wsA, env.ownerID)
	defer tx.Rollback()
	if err := tx.QueryRow(propose, env.wsA, draft, fact, "cash", env.ownerID, 40000, "deposit").Scan(&proposal); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	const post = `INSERT INTO rental_payments
        (workspace_id,rental_contract_id,rental_agreed_price_id,proposal_id,client_request_id,amount_minor,currency,method,proposed_by,proposed_at,approved_by,approved_at,tendered_minor,excess_action)
        SELECT workspace_id,rental_contract_id,rental_agreed_price_id,id,'approval',amount_minor,currency,method,proposed_by,proposed_at,$2,now(),$3,$4
        FROM rental_payment_proposals WHERE id=$1`
	for _, tc := range []struct {
		received, action any
		valid            bool
	}{
		{40001, "deposit", false}, {40000, "change", false}, {nil, nil, false}, {40000, "deposit", true},
	} {
		tx := tenantTx(t, db, env.wsA, env.ownerID)
		_, err := tx.Exec(post, proposal, env.ownerID, tc.received, tc.action)
		_ = tx.Rollback()
		if tc.valid && err != nil {
			t.Fatalf("exact allocation: %v", err)
		}
		if !tc.valid && (err == nil || !strings.Contains(err.Error(), "42501")) {
			t.Fatalf("changed allocation (%v): want RLS rejection, got %v", tc, err)
		}
	}
}
