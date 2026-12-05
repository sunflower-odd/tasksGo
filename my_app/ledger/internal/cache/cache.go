package cache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
		fmt.Printf("Redis unavailable at startup (%s): %v\n", addr, err)
		return client, nil
	}

	fmt.Println("Connected to Redis")

	return client, nil
}

type ReportCache struct {
	client *redis.Client
}

const reportCacheTTL = 30 * time.Second

type BudgetCache struct {
	client *redis.Client
}

const budgetCacheTTL = 30 * time.Second

func NewReportCache(client *redis.Client) *ReportCache {
	return &ReportCache{client: client}
}

func NewBudgetCache(client *redis.Client) *BudgetCache {
	return &BudgetCache{client: client}
}

func (c *BudgetCache) GetBudgets(ctx context.Context, ownerID int64) ([]domain.Budget, bool) {
	if c == nil || c.client == nil {
		fmt.Println("cache: Redis is not initialized, get data from db")
		return nil, false
	}

	cacheKey := fmt.Sprintf("budgets:owner:%d", ownerID)
	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	data, err := c.client.Get(cacheCtx, cacheKey).Bytes()
	if errors.Is(err, redis.Nil) {
		fmt.Println("cache miss:", cacheKey)
		return nil, false
	}

	if err != nil {
		fmt.Println("cache: error getting data from Redis, get data from db:", err)
		return nil, false
	}

	var cached []domain.Budget
	if err := json.Unmarshal(data, &cached); err != nil {
		fmt.Println("cache: could not parse cached budgets, get data from db:", cacheKey, err)
		return nil, false
	}

	fmt.Println("cache hit:", cacheKey)
	return cached, true
}

func (c *ReportCache) Get(ctx context.Context, ownerID int64, from, to string) (domain.Report, bool) {
	if c == nil || c.client == nil {
		fmt.Println("cache: Redis is not initialized, get data from db")
		return domain.Report{}, false
	}

	cacheKey := reportKeyPrefix(ownerID) + from + ":" + to

	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	data, err := c.client.Get(cacheCtx, cacheKey).Bytes()
	if errors.Is(err, redis.Nil) {
		fmt.Println("cache miss:", cacheKey)
		return domain.Report{}, false
	}

	if err != nil {
		fmt.Println("cache: error getting data from Redis, get data from db:", err)
		return domain.Report{}, false
	}

	var cached domain.Report
	if err := json.Unmarshal(data, &cached); err != nil {
		fmt.Println("cache: could not parse cached report, get data from db:", cacheKey, err)
		return domain.Report{}, false
	}
	if cached.Categories == nil {
		fmt.Println("cache miss:", cacheKey)
		return domain.Report{}, false
	}

	fmt.Println("cache hit:", cacheKey)
	return cached, true
}

func (c *ReportCache) Set(ctx context.Context, ownerID int64, report domain.Report) {
	if c == nil || c.client == nil {
		fmt.Println("cache: Redis is not initialized, skip cache write")
		return
	}

	cacheKey := reportKeyPrefix(ownerID) + report.StartDate + ":" + report.EndDate
	data, err := json.Marshal(report)
	if err != nil {
		fmt.Println("cache: could not serialize report:", err)
		return
	}
	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	if err := c.client.Set(cacheCtx, cacheKey, data, reportCacheTTL).Err(); err != nil {
		fmt.Println("cache: could not write to Redis:", err)
		return
	}
	fmt.Println("cache set:", cacheKey, "TTL", reportCacheTTL)
}

func (c *ReportCache) DeleteReports(ctx context.Context, ownerID int64) {
	if c == nil || c.client == nil {
		return
	}
	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	pattern := reportKeyPrefix(ownerID) + "*"
	var cursor uint64
	for {
		keys, next, err := c.client.Scan(cacheCtx, cursor, pattern, 100).Result()
		if err != nil {
			fmt.Printf("cache: could not find reports for owner %d: %v\n", ownerID, err)
			return
		}
		if len(keys) > 0 {
			if err := c.client.Del(cacheCtx, keys...).Err(); err != nil {
				fmt.Printf("cache: could not delete reports for owner %d: %v\n", ownerID, err)
				return
			}
		}
		if next == 0 {
			return
		}
		cursor = next
	}
}

func reportKeyPrefix(ownerID int64) string {
	return fmt.Sprintf("report:summary:owner:%d:", ownerID)
}

func (c *BudgetCache) SetBudgets(ctx context.Context, ownerID int64, budgets []domain.Budget) {
	if c == nil || c.client == nil {
		fmt.Println("cache: Redis is not initialized, skip cache write")
		return
	}

	data, err := json.Marshal(budgets)
	if err != nil {
		fmt.Println("cache: could not serialize budgets:", err)
		return
	}

	cacheKey := fmt.Sprintf("budgets:owner:%d", ownerID)
	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	if err := c.client.Set(cacheCtx, cacheKey, data, budgetCacheTTL).Err(); err != nil {
		fmt.Println("cache: could not write to Redis:", err)
		return
	}
	fmt.Println("cache set:", cacheKey, "TTL", budgetCacheTTL)
}

func (c *BudgetCache) DeleteBudgets(ctx context.Context, ownerID int64) {
	if c == nil || c.client == nil {
		fmt.Println("cache: Redis is not initialized, skip cache delete")
		return
	}
	cacheKey := fmt.Sprintf("budgets:owner:%d", ownerID)

	cacheCtx, cancel := context.WithTimeout(ctx, redisTimeout)
	defer cancel()
	if err := c.client.Del(cacheCtx, cacheKey).Err(); err != nil {
		fmt.Printf("cache: could not delete %s from Redis: %v\n", cacheKey, err)
	}
}
