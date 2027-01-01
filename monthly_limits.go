package main

import "log"

// A limit belongs to the month it was set in. A new month starts with none.
// An empty category means the overall monthly budget.
const upsertMonthLimit = `
	INSERT INTO monthly_limits (user_id, month, category, amount)
	VALUES ($1, $2, $3, $4)
	ON CONFLICT (user_id, month, category) DO UPDATE SET amount = EXCLUDED.amount`

func setupMonthlyLimits() {
	if db == nil {
		return
	}
	tx, err := db.Begin()
	if err != nil {
		log.Fatalf("monthly limits: %v", err)
	}
	defer tx.Rollback()

	var exists bool
	if err := tx.QueryRow(`SELECT to_regclass('monthly_limits') IS NOT NULL`).Scan(&exists); err != nil {
		log.Fatalf("monthly limits: %v", err)
	}
	if exists {
		return
	}
	// The first run files the limits already saved under last month.
	last := addMonth(currentMonth(), -1)
	steps := []struct {
		query string
		args  []any
	}{
		{`CREATE TABLE monthly_limits (
			user_id INTEGER NOT NULL, month TEXT NOT NULL, category TEXT NOT NULL,
			amount DOUBLE PRECISION NOT NULL, PRIMARY KEY (user_id, month, category))`, nil},
		{`ALTER TABLE monthly_limits ENABLE ROW LEVEL SECURITY`, nil},
		{`INSERT INTO monthly_limits SELECT user_id, $1, '', budget_limit FROM settings WHERE budget_limit > 0`, []any{last}},
		{`INSERT INTO monthly_limits SELECT user_id, $1, category, limit_amount FROM category_budgets WHERE limit_amount > 0`, []any{last}},
	}
	for _, s := range steps {
		if _, err := tx.Exec(s.query, s.args...); err != nil {
			log.Fatalf("monthly limits: %v", err)
		}
	}
	if err := tx.Commit(); err != nil {
		log.Fatalf("monthly limits: %v", err)
	}
}

// monthlyLimit is the overall budget for one month, or 0 if none was set.
func monthlyLimit(userID int, month string) (float64, error) {
	var amount float64
	err := db.QueryRow(
		`SELECT COALESCE(MAX(amount), 0) FROM monthly_limits
		 WHERE user_id = $1 AND month = $2 AND category = ''`,
		userID, month,
	).Scan(&amount)
	return amount, err
}

func categoryLimits(userID int) (map[string]float64, error) {
	return categoryLimitsFor(userID, currentMonth())
}

func saveCategoryBudgets(userID int, categories []string, limits []float64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	month := currentMonth()
	if _, err := tx.Exec(`DELETE FROM monthly_limits WHERE user_id = $1 AND month = $2 AND category <> ''`,
		userID, month); err != nil {
		return err
	}
	for i, category := range categories {
		if category == "" || i >= len(limits) || limits[i] <= 0 {
			continue
		}
		if _, err := tx.Exec(upsertMonthLimit, userID, month, category, limits[i]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func clearCategoryBudgets(userID int) error {
	_, err := db.Exec(`DELETE FROM monthly_limits WHERE user_id = $1 AND month = $2 AND category <> ''`,
		userID, currentMonth())
	return err
}
