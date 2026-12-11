package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"ledger/internal/domain"
)

const redisTimeout = 200 * time.Millisecond

func getEnv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func Connect() (*redis.Client, error) {
	addr := getEnv("REDIS_ADDR", "localhost:6379")
	password := os.Getenv("REDIS_PASSWORD")

	dbNum, err := strconv.Atoi(getEnv("REDIS_DB", "0"))
	if err != nil {
		return nil, fmt.Errorf("invalid REDIS_DB: %w", err)
	}

	client := redis.NewClient(&redis.Options{
		Addr:                  addr,
		Password:              password,
		DB:                    dbNum,
		ContextTimeoutEnabled: true,
		DialTimeout:           redisTimeout,
		ReadTimeout:           redisTimeout,
		WriteTimeout:          redisTimeout,
		PoolTimeout:           redisTimeout,
		DialerRetries:         1,
		MaxRetries:            -1,
	})

	ctx, cancel := context.WithTimeout(context.Background(), redisTimeout)
	defer cancel()

	if err := client.Ping(ctx).Err(); err != nil {
		log.Printf("Redis unavailable at startup (%s): %v", addr, err)
	}

	return client, nil
}

type ReportCache struct {
	client   *redis.Client
	counters *cacheCounters
}

const reportCacheTTL = 30 * time.Second

type BudgetCache struct {
	client  *redis.Client
	metrics *Metrics
}

const budgetCacheTTL = 30 * time.Second

func NewReportCache(client *redis.Client, metrics *Metrics) *ReportCache {
	return &ReportCache{client: client, counters: &metrics.report}
}

func NewBudgetCache(client *redis.Client, metrics *Metrics) *BudgetCache {
	return &BudgetCache{client: client, metrics: metrics}
}

func (c *BudgetCache) GetBudgets(ctx context.Context, ownerID int64) ([]domain.Budget, bool) {
	if c == nil || c.client == nil {
		return nil, false
	}

	cacheKey := fmt.Sprintf("budgets:owner:%d", ownerID)
	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	data, err := c.client.Get(cacheCtx, cacheKey).Bytes()
	if errors.Is(err, redis.Nil) {
		c.metrics.budget.misses.Add(1)
		return nil, false
	}

	if err != nil {
		c.metrics.budget.readErrors.Add(1)
		return nil, false
	}

	var cached []domain.Budget
	if err := json.Unmarshal(data, &cached); err != nil {
		c.metrics.budget.readErrors.Add(1)
		return nil, false
	}

	c.metrics.budget.hits.Add(1)
	return cached, true
}

func (c *ReportCache) Get(ctx context.Context, ownerID, version int64, from, to string) (domain.Report, bool) {
	if c == nil || c.client == nil {
		return domain.Report{}, false
	}

	cacheKey := reportKey(ownerID, version, from, to)

	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	data, err := c.client.Get(cacheCtx, cacheKey).Bytes()
	if errors.Is(err, redis.Nil) {
		c.counters.misses.Add(1)
		return domain.Report{}, false
	}

	if err != nil {
		c.counters.readErrors.Add(1)
		return domain.Report{}, false
	}

	var cached domain.Report
	if err := json.Unmarshal(data, &cached); err != nil || cached.Categories == nil {
		c.counters.readErrors.Add(1)
		return domain.Report{}, false
	}

	c.counters.hits.Add(1)
	return cached, true
}

func (c *ReportCache) Set(ctx context.Context, ownerID, version int64, report domain.Report) {
	if c == nil || c.client == nil {
		return
	}

	cacheKey := reportKey(ownerID, version, report.StartDate, report.EndDate)
	data, err := json.Marshal(report)
	if err != nil {
		c.counters.writeErrors.Add(1)
		return
	}
	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	if err := c.client.Set(cacheCtx, cacheKey, data, reportCacheTTL).Err(); err != nil {
		c.counters.writeErrors.Add(1)
	}
}

func reportKey(ownerID, version int64, from, to string) string {
	return fmt.Sprintf("report:summary:v1:owner:%d:v%d:%s:%s", ownerID, version, from, to)
}

func (c *BudgetCache) SetBudgets(ctx context.Context, ownerID int64, budgets []domain.Budget) {
	if c == nil || c.client == nil {
		return
	}

	data, err := json.Marshal(budgets)
	if err != nil {
		c.metrics.budget.writeErrors.Add(1)
		return
	}

	cacheKey := fmt.Sprintf("budgets:owner:%d", ownerID)
	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	if err := c.client.Set(cacheCtx, cacheKey, data, budgetCacheTTL).Err(); err != nil {
		c.metrics.budget.writeErrors.Add(1)
	}
}

func (c *BudgetCache) DeleteBudgets(ctx context.Context, ownerID int64) {
	if c == nil || c.client == nil {
		return
	}
	cacheKey := fmt.Sprintf("budgets:owner:%d", ownerID)

	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	if err := c.client.Del(cacheCtx, cacheKey).Err(); err != nil {
		c.metrics.budgetInvalidationErrors.Add(1)
	}
}
