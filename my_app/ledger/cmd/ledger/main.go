package main

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"

	"ledger"
	"ledger/internal/app"
)

func main() {
	const ownerID int64 = 1

	log.Print("Ledger service started")

	ctx := context.Background()
	svc, closeFn, err := app.New(ctx)
	if err != nil {
		log.Fatalf("Could not init ledger: %v", err)
	}
	defer closeFn()
	log.Print("Connected to database")

	tx := ledger.Transaction{
		ID:       10,
		Amount:   100,
		Category: "food",
		Date:     "2026-10-10",
	}

	budget := ledger.Budget{
		Category: "food",
		Limit:    5000,
		Period:   "2026/10",
	}

	if err := ledger.CheckValid(tx); err != nil {
		log.Println("Transaction validation failed:", err)
	} else {
		log.Print("Transaction is valid")
	}

	if err := ledger.CheckValid(budget); err != nil {
		log.Println("Budget validation failed:", err)
	} else {
		log.Print("Budget is valid")
	}

	for _, budget := range []ledger.Budget{
		{Category: "food", Limit: 5000, Period: "2026/10"},
		{Category: "electronics", Limit: 100000, Period: "2026/10"},
		{Category: "furniture", Limit: 200000, Period: "2026/10"},
	} {
		if err := svc.SetBudget(ctx, ownerID, budget); err != nil {
			log.Printf("Could not set budget for %q: %v", budget.Category, err)
			return
		}
	}

	f, err := os.Open("budgets.json")
	if err != nil {
		log.Println("file can not be open:", err)
		return
	}
	defer f.Close()

	err = ledger.LoadBudgets(ctx, svc, ownerID, bufio.NewReader(f))

	if err != nil {
		log.Println("file can not be read:", err)
		return
	}

	transactions, err := svc.ListTransactions(ctx, ownerID)
	if err != nil {
		log.Println("Could not list transactions:", err)
		return
	}

	for _, tx := range []ledger.Transaction{
		{Amount: 3000, Category: "food", Description: "покупка", Date: "2026-10-01"},
		{Amount: 60000, Category: "electronics", Description: "profit", Date: "2026-10-11"},
		{Amount: 0, Category: "profit", Description: "profit", Date: "2026-10-11"},
		{Amount: 50, Category: "profit", Description: "profit", Date: "2026-10-12"},
	} {
		exists := false
		for _, existing := range transactions {
			if existing.Amount == tx.Amount && existing.Category == tx.Category &&
				existing.Description == tx.Description && existing.Date == tx.Date {
				exists = true
				break
			}
		}
		if exists {
			log.Printf("Transaction already exists: %s, %s, %.2f", tx.Date, tx.Category, tx.Amount)
			continue
		}
		created, err := svc.AddTransaction(ctx, ownerID, tx)
		if err != nil {
			log.Println("Transaction has been rejected:", err)
			continue
		}
		transactions = append(transactions, created)
	}

	fmt.Println(transactions)

	for i := 0; i < 2; i++ {
		report, err := svc.GetReportSummary(ctx, ownerID, "2026-10-01", "2026-10-31")
		if err != nil {
			log.Println("Could not get report:", err)
			continue
		}
		fmt.Printf("Report %d: %+v\n", i+1, report)
	}
}
