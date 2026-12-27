package ports

import (
	"context"
	"time"
)

type SettlementBlocker struct {
	RequestID   string `json:"requestId"`
	TenantID    string `json:"tenantId"`
	Status      string `json:"status" enum:"pending,review"`
	Attempts    int    `json:"attempts"`
	CreatedTime int64  `json:"createdTime"`
	SealedTime  int64  `json:"sealedTime"`
}

type SettlementHealth struct {
	AdmissionOpen        bool                `json:"admissionOpen"`
	ControlPaused        bool                `json:"controlPaused"`
	CheckedAt            int64               `json:"checkedAt"`
	PendingCount         int64               `json:"pendingCount"`
	ReviewCount          int64               `json:"reviewCount"`
	OverdueCount         int64               `json:"overdueCount"`
	BlockerTenants       int64               `json:"blockerTenants"`
	OldestPendingSeconds int64               `json:"oldestPendingSeconds"`
	OpenTenantDueMicro   int64               `json:"openTenantDueMicro"`
	OpenUserDueMicro     int64               `json:"openUserDueMicro"`
	Blockers             []SettlementBlocker `json:"blockers" doc:"待复核与超时待结算各取最早封存的 20 条，计数包含全部未处理记录"`
}

type GlobalStats struct {
	Currency                string  `json:"currency"`
	TenantRechargePaidMinor int64   `json:"tenantRechargePaidMinor"`
	TenantRechargeAmountUSD float64 `json:"tenantRechargeAmountUsd"`
	ActiveTenants           int64   `json:"activeTenants"`
	TenantTotalBalanceUSD   float64 `json:"tenantTotalBalanceUsd"`
	UserRechargePaidMinor   int64   `json:"userRechargePaidMinor"`
	UserRechargeAmountUSD   float64 `json:"userRechargeAmountUsd"`
	NewUsers                int64   `json:"newUsers"`
	UserTotalBalanceUSD     float64 `json:"userTotalBalanceUsd"`
}

type ConsumptionTrendPoint struct {
	Day   time.Time
	Total float64
}

type ConsumptionTrendQuery struct {
	TimeFrom    *time.Time
	TimeTo      *time.Time
	TenantID    *string
	AccountType *int64
}

type ResourceStatistic struct {
	ClientID   string
	ClientName string
	Total      float64
}

type ResourceStatisticsQuery struct {
	TimeFrom *time.Time
	TimeTo   *time.Time
	TenantID *string
}

type AdminDashboardReader interface {
	SettlementHealth(ctx context.Context) (SettlementHealth, error)
	GetGlobalStats(ctx context.Context, timeFrom, timeTo *time.Time) (GlobalStats, error)
	GetConsumptionTrend(ctx context.Context, query ConsumptionTrendQuery) ([]ConsumptionTrendPoint, error)
	GetResourceStatistics(ctx context.Context, query ResourceStatisticsQuery) ([]ResourceStatistic, error)
}
