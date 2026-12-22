// Package main adalah business API UMNIA (F1-01 skeleton + F1-02 database
// + F1-03 identity/workspace).
//
// Readiness memeriksa PostgreSQL bisnis bila BUSINESS_DATABASE_URL terisi;
// tanpa URL itu, database dilaporkan "not_configured" (bukan bukti database
// siap). Endpoint auth/workspace mengembalikan 503 bila db nil.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

type healthResponse struct {
	Status  string `json:"status"`
	Service string `json:"service"`
}

type readinessResponse struct {
	Status  string            `json:"status"`
	Service string            `json:"service"`
	Checks  map[string]string `json:"checks"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok", Service: "business-api"})
}

func handleHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok", Service: "business-api"})
}

// databaseStatus mem-ping PostgreSQL bisnis bila URL-nya dikonfigurasi.
// Ping dibatasi 2 detik supaya readiness tidak menggantung pada DB mati.
// Ping saja tidak cukup: database kosong tanpa skema harus dilaporkan
// "error" (degraded), bukan "ok" — jadi readiness juga memeriksa migrasi
// identity F1-03 dan registry katalog F1-04A sudah terapan.
func databaseStatus() string {
	url := os.Getenv("BUSINESS_DATABASE_URL")
	if url == "" {
		return "not_configured"
	}
	db, err := sql.Open("pgx", url)
	if err != nil {
		return "error"
	}
	defer db.Close()
	return checkDatabase(db)
}

func checkDatabase(db *sql.DB) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return "error"
	}
	var count int
	// Operator-only markers are checked by their grant routines.
	err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM schema_migrations WHERE version IN ('001_init', '002_identity', '003_modules', '004_module_installations', '005_core_master_data', '006_rental_contracts', '007_asset_availability', '008_price_versions', '009_rental_agreed_prices', '010_rental_custody', '012_rental_damaged_lost_return', '013_rental_payments', '015_inventory_basic', '016_rental_late_fee_settings', '017_rental_component_returns', '018_workspace_directory', '019_billing_periods', '020_current_quote_basis', '021_owner_payment_approval', '022_payment_overpayment', '023_damage_assessments', '024_rental_exchanges', '025_rental_late_charges', '026_customer_deposit_adjustments', '027_master_data_maintenance', '028_price_retirement', '029_workspace_staff', '030_workspace_backup', '031_ai_settings', '032_finance_expenses','033_finance_parties','034_finance_due_dates','035_finance_budgets','036_asset_recoveries','037_rental_settlements','038_deposit_payments','039_rental_document_profiles','040_rental_collections','041_customer_contacts','042_directory_reads','043_correction_evidence','044_billing_reads','045_archive_component_check','046_finance_editions')`).Scan(&count)
	if err != nil || count != 44 {
		return "error"
	}
	return "ok"
}

func handleReadyz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	dbStatus := databaseStatus()
	status := "ok"
	code := http.StatusOK
	if dbStatus == "error" {
		// DB dikonfigurasi tapi tidak terjangkau: belum siap melayani.
		status = "degraded"
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, readinessResponse{
		Status:  status,
		Service: "business-api",
		Checks:  map[string]string{"http": "ok", "database": dbStatus},
	})
}

// newMux dipakai main dan tes, supaya tes menguji handler yang sama
// dengan yang benar-benar dijalankan server. db boleh nil (untuk tes
// health/readiness); handler auth/workspace membalas 503 dalam kasus itu.
func newMux(db *sql.DB) *http.ServeMux {
	srv := &server{db: db}
	mux := http.NewServeMux()
	mux.HandleFunc("/", handleRoot)
	mux.HandleFunc("/healthz", handleHealthz)
	mux.HandleFunc("/readyz", handleReadyz)
	mux.HandleFunc("POST /auth/register", srv.handleRegister)
	mux.HandleFunc("POST /auth/login", srv.handleLogin)
	mux.HandleFunc("GET /workspaces", srv.authMiddleware(srv.handleListWorkspaces))
	mux.HandleFunc("POST /workspaces", srv.authMiddleware(srv.handleCreateWorkspace))
	mux.HandleFunc("GET /workspaces/{id}/backup", srv.authMiddleware(srv.handleWorkspaceArchive))
	mux.HandleFunc("POST /workspaces/{id}/backup/{scope}/{operation}", srv.authMiddleware(srv.handleWorkspaceArchive))
	mux.HandleFunc("GET /workspaces/{id}", srv.authMiddleware(srv.handleGetWorkspace))
	mux.HandleFunc("GET /external/v1/workspaces/{id}/modules", srv.handleExternalModules)
	mux.HandleFunc("GET /workspaces/{id}/module-key", srv.authMiddleware(srv.handleModuleKey))
	mux.HandleFunc("PUT /workspaces/{id}/module-key", srv.authMiddleware(srv.handleModuleKey))
	mux.HandleFunc("GET /workspaces/{id}/subscriptions", srv.authMiddleware(srv.handleSubscription))
	mux.HandleFunc("POST /workspaces/{id}/subscriptions/quote", srv.authMiddleware(srv.handleSubscription))
	mux.HandleFunc("POST /workspaces/{id}/subscriptions/trial", srv.authMiddleware(srv.handleSubscription))
	mux.HandleFunc("POST /workspaces/{id}/subscriptions/cancel", srv.authMiddleware(srv.handleSubscription))
	mux.HandleFunc("POST /workspaces/{id}/subscriptions/checkout", srv.authMiddleware(srv.handleSubscription))
	mux.HandleFunc("GET /workspaces/{id}/ai-settings", srv.authMiddleware(srv.handleAISettings))
	mux.HandleFunc("PUT /workspaces/{id}/ai-settings", srv.authMiddleware(srv.handleAISettings))
	mux.HandleFunc("GET /workspaces/{id}/ai-chat", srv.authMiddleware(srv.handleAIChat))
	mux.HandleFunc("POST /workspaces/{id}/ai-chat", srv.authMiddleware(srv.handleAIChat))
	mux.HandleFunc("GET /workspaces/{id}/ai-sandbox", srv.authMiddleware(srv.handleAISandbox))
	mux.HandleFunc("POST /workspaces/{id}/ai-sandbox", srv.authMiddleware(srv.handleAISandbox))
	mux.HandleFunc("POST /workspaces/{id}/simulation-examples", srv.authMiddleware(srv.handleAISandbox))
	mux.HandleFunc("POST /workspaces/{id}/members/{member}/update", srv.authMiddleware(srv.handleUpdateMember))
	mux.HandleFunc("GET /workspaces/{id}/members", srv.authMiddleware(srv.handleListMembers))
	mux.HandleFunc("GET /workspaces/{id}/overview", srv.authMiddleware(srv.handleOverview))
	mux.HandleFunc("GET /workspaces/{id}/modules", srv.authMiddleware(srv.handleListModules))
	mux.HandleFunc("POST /workspaces/{id}/modules/{module_id}/activate", srv.authMiddleware(srv.handleActivateModule))
	mux.HandleFunc("POST /workspaces/{id}/modules/{module_id}/deactivate", srv.authMiddleware(srv.handleDeactivateModule))
	mux.HandleFunc("GET /workspaces/{id}/modules/{module_id}", srv.authMiddleware(srv.handleGetModuleState))
	mux.HandleFunc("POST /workspaces/{id}/customers/{record}/edit", srv.authMiddleware(srv.changeMasterRecord("customer", "edit")))
	mux.HandleFunc("POST /workspaces/{id}/customers/{record}/delete", srv.authMiddleware(srv.changeMasterRecord("customer", "delete")))
	mux.HandleFunc("POST /workspaces/{id}/customers", srv.authMiddleware(srv.handleCreateCustomer))
	mux.HandleFunc("POST /workspaces/{id}/customers/{customer}/deposit-adjustments", srv.authMiddleware(srv.handleDepositAdjustment))
	mux.HandleFunc("POST /workspaces/{id}/customers/import", srv.authMiddleware(srv.importCustomers))
	mux.HandleFunc("POST /workspaces/{id}/catalog/items/import", srv.authMiddleware(srv.importCatalog))
	mux.HandleFunc("POST /workspaces/{id}/customers/search", srv.authMiddleware(srv.searchCustomers))
	mux.HandleFunc("POST /workspaces/{id}/customers/search/export", srv.authMiddleware(srv.searchCustomers))
	mux.HandleFunc("POST /workspaces/{id}/customers/{customer}/contact", srv.authMiddleware(srv.saveCustomerContact))
	mux.HandleFunc("GET /workspaces/{id}/customers/{customer}/profile", srv.authMiddleware(srv.customerProfile("profile")))
	mux.HandleFunc("GET /workspaces/{id}/customers/{customer}/payments", srv.authMiddleware(srv.customerProfile("payments")))
	mux.HandleFunc("GET /workspaces/{id}/customers/{customer}/collections", srv.authMiddleware(srv.customerProfile("collections")))
	mux.HandleFunc("GET /workspaces/{id}/customers/{customer}/deposit-history", srv.authMiddleware(srv.handleDepositHistory))
	mux.HandleFunc("GET /workspaces/{id}/customers", srv.authMiddleware(srv.handleListCustomers))
	mux.HandleFunc("POST /workspaces/{id}/catalog/items/{record}/edit", srv.authMiddleware(srv.changeMasterRecord("catalog_item", "edit")))
	mux.HandleFunc("POST /workspaces/{id}/catalog/items/{record}/delete", srv.authMiddleware(srv.changeMasterRecord("catalog_item", "delete")))
	mux.HandleFunc("POST /workspaces/{id}/catalog/items", srv.authMiddleware(srv.handleCreateCatalogItem))
	mux.HandleFunc("GET /workspaces/{id}/catalog/items", srv.authMiddleware(srv.handleListCatalogItems))
	mux.HandleFunc("GET /workspaces/{id}/rental/late-fee-settings", srv.authMiddleware(srv.handleGetLateFeeSettings))
	mux.HandleFunc("GET /workspaces/{id}/rental/document-profile", srv.authMiddleware(srv.handleDocumentProfile))
	mux.HandleFunc("POST /workspaces/{id}/rental/late-fee-settings", srv.authMiddleware(srv.handleSaveLateFeeSettings))
	mux.HandleFunc("POST /workspaces/{id}/rental/document-profile", srv.authMiddleware(srv.handleDocumentProfile))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts", srv.authMiddleware(srv.handleCreateRentalContract))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts", srv.authMiddleware(srv.handleListRentalContracts))
	mux.HandleFunc("POST /workspaces/{id}/assets/import", srv.authMiddleware(srv.importAssets))
	mux.HandleFunc("POST /workspaces/{id}/prices/import", srv.authMiddleware(srv.importPrices))
	mux.HandleFunc("POST /workspaces/{id}/assets", srv.authMiddleware(srv.handleCreateAsset))
	mux.HandleFunc("GET /workspaces/{id}/assets", srv.authMiddleware(srv.handleListAssets))
	for _, method := range []string{"GET", "POST"} {
		mux.HandleFunc(method+" /workspaces/{id}/assets/{asset_id}/recoveries", srv.authMiddleware(srv.handleAssetRecovery))
	}
	mux.HandleFunc("GET /workspaces/{id}/assets/{asset_id}/components", srv.authMiddleware(srv.handleAssetComponents))
	mux.HandleFunc("POST /workspaces/{id}/assets/{asset_id}/components", srv.authMiddleware(srv.handleAssetComponents))
	mux.HandleFunc("GET /workspaces/{id}/inventory/stock", srv.authMiddleware(srv.handleListInventory))
	mux.HandleFunc("GET /workspaces/{id}/inventory/movements", srv.authMiddleware(srv.handleListInventory))
	mux.HandleFunc("POST /workspaces/{id}/inventory/movements", srv.authMiddleware(srv.handlePostInventory))
	mux.HandleFunc("GET /workspaces/{id}/assets/{asset_id}/availability", srv.authMiddleware(srv.handleGetAssetAvailability))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/holds", srv.authMiddleware(srv.handleCreateHold))
	mux.HandleFunc("POST /workspaces/{id}/rental/holds/{hold_id}/release", srv.authMiddleware(srv.handleReleaseHold))
	mux.HandleFunc("GET /workspaces/{id}/rental/holds", srv.authMiddleware(srv.handleListHolds))
	mux.HandleFunc("GET /workspaces/{id}/prices", srv.authMiddleware(srv.handleListPrices))
	mux.HandleFunc("POST /workspaces/{id}/catalog/items/{item_id}/prices/{price_id}/edit", srv.authMiddleware(srv.handleChangePrice))
	mux.HandleFunc("POST /workspaces/{id}/catalog/items/{item_id}/prices/{price_id}/remove", srv.authMiddleware(srv.handleChangePrice))
	mux.HandleFunc("POST /workspaces/{id}/catalog/items/{item_id}/prices", srv.authMiddleware(srv.handleCreatePrice))
	mux.HandleFunc("GET /workspaces/{id}/catalog/items/{item_id}/prices", srv.authMiddleware(srv.handleListPrices))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts/{draft_id}/quote", srv.authMiddleware(srv.handleGetRentalQuote))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/accept-price", srv.authMiddleware(srv.handleAcceptPrice))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts/{draft_id}/agreed-price", srv.authMiddleware(srv.handleGetAgreedPrice))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/handover", srv.authMiddleware(srv.handleHandoverRental))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/return", srv.authMiddleware(srv.handleReturnRental))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts/{draft_id}/custody", srv.authMiddleware(srv.handleGetCustody))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts/{draft_id}/component-returns", srv.authMiddleware(srv.handleComponentReturns))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts/{draft_id}/damage-assessment", srv.authMiddleware(srv.handleDamageAssessment))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts/{draft_id}/loss-assessment", srv.authMiddleware(srv.handleLossAssessment))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/damage-assessment", srv.authMiddleware(srv.handleDamageAssessment))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/loss-assessment", srv.authMiddleware(srv.handleLossAssessment))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts/{draft_id}/exchange", srv.authMiddleware(srv.handleRentalExchange))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/exchange", srv.authMiddleware(srv.handleRentalExchange))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/component-returns", srv.authMiddleware(srv.handleComponentReturns))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/payment-proposals", srv.authMiddleware(srv.handleProposePayment))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/payment-proposals/{proposal_id}/approvals", srv.authMiddleware(srv.handleApprovePayment))
	for _, method := range []string{"GET", "POST"} {
		mux.HandleFunc(method+" /workspaces/{id}/reversal-proposals/{proposal_id}/evidence", srv.authMiddleware(srv.correctionEvidence))
	}
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/payments/{payment_id}/reversal-proposals", srv.authMiddleware(srv.handleProposeReversal))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/payments/{payment_id}/reversal-proposals/{proposal_id}/approvals", srv.authMiddleware(srv.handleApproveReversal))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts/{draft_id}/payments", srv.authMiddleware(srv.handleGetPayments))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts/{draft_id}/collections", srv.authMiddleware(srv.handleRentalCollections))
	mux.HandleFunc("POST /workspaces/{id}/rental/contracts/{draft_id}/collections", srv.authMiddleware(srv.handleRentalCollections))
	mux.HandleFunc("GET /workspaces/{id}/rental/contracts/{draft_id}/documents", srv.authMiddleware(srv.handleRentalDocuments))
	mux.HandleFunc("GET /workspaces/{id}/simulation-snapshot/{module}", srv.authMiddleware(srv.handleSimulationSnapshot))
	mux.HandleFunc("POST /workspaces/{id}/finance/budgets", srv.authMiddleware(srv.handleFinanceBudget))
	mux.HandleFunc("POST /workspaces/{id}/finance/expenses", srv.authMiddleware(srv.handleExpense))
	mux.HandleFunc("GET /workspaces/{id}/finance/results", srv.authMiddleware(srv.handleFinanceResults))
	mux.HandleFunc("GET /workspaces/{id}/finance/edition-preview", srv.authMiddleware(srv.financeEditionPreview))
	mux.HandleFunc("GET /workspaces/{id}/finance/deposits", srv.authMiddleware(srv.handleFinanceDeposits))
	mux.HandleFunc("GET /workspaces/{id}/finance/receivables", srv.authMiddleware(srv.handleRentalReceivables))
	mux.HandleFunc("GET /workspaces/{id}/finance/receivables/export", srv.authMiddleware(srv.handleRentalReceivables))
	mux.HandleFunc("GET /workspaces/{id}/finance/deposits/export", srv.authMiddleware(srv.handleFinanceDeposits))
	mux.HandleFunc("GET /workspaces/{id}/finance/summary", srv.authMiddleware(srv.handleGetFinanceSummary))
	mux.HandleFunc("POST /workspaces/{id}/invites", srv.authMiddleware(srv.handleCreateInvite))
	mux.HandleFunc("POST /invites/accept", srv.authMiddleware(srv.handleAcceptInvite))
	mux.HandleFunc("GET /workspaces/{id}/audit", srv.authMiddleware(srv.handleListAudit))
	return mux
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	addr := envOr("HTTP_LISTEN_ADDR", ":8080")
	// Koneksi dibuka tanpa ping: server tetap menyala bila DB mati, dan
	// /readyz yang melaporkan status database (pola F1-02).
	var db *sql.DB
	if url := os.Getenv("BUSINESS_DATABASE_URL"); url != "" {
		var err error
		db, err = sql.Open("pgx", url)
		if err != nil {
			log.Fatalf("open database: %v", err)
		}
		defer db.Close()
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           newMux(db),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("business-api listening on %s (env=%s)", addr, envOr("APP_ENV", "development"))
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
