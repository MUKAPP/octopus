package op

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"
)

const (
	TrendGranularityHour  = "hour"
	TrendGranularity3Hour = "3h"
	TrendGranularity6Hour = "6h"
	TrendGranularityDay   = "day"
	TrendGranularityWeek  = "week"
	TrendGranularityMonth = "month"
)

func chooseTrendGranularity(spanDays int) string {
	switch {
	case spanDays <= 2:
		return TrendGranularityHour
	case spanDays <= 5:
		return TrendGranularity3Hour
	case spanDays <= 10:
		return TrendGranularity6Hour
	case spanDays <= 90:
		return TrendGranularityDay
	case spanDays <= 365:
		return TrendGranularityWeek
	default:
		return TrendGranularityMonth
	}
}

func formatTrendDateDashed(date string) string {
	if len(date) != 8 {
		return date
	}
	return date[:4] + "-" + date[4:6] + "-" + date[6:8]
}

// statsAnalyticsTrendResolve resolves the dynamic trend granularity for the query range
// and replaces result.Trend when sub-daily or week/month aggregation applies.
// It returns true if cache coverage for result.Trend has already been computed.
func statsAnalyticsTrendResolve(ctx context.Context, filter StatsAnalyticsFilter, result *StatsAnalyticsResponse, now time.Time) (bool, error) {
	result.ServerNow = now.Format(time.RFC3339)

	var startDate, endDate string
	if filter.StartDate != nil && filter.EndDate != nil {
		startDate = *filter.StartDate
		endDate = *filter.EndDate
		today := now.Format("20060102")
		if endDate > today {
			maxEnd := today
			if len(result.Trend) > 0 && result.Trend[len(result.Trend)-1].Date > maxEnd {
				maxEnd = result.Trend[len(result.Trend)-1].Date
			}
			if startDate <= maxEnd {
				endDate = maxEnd
			}
		}
	} else {
		if len(result.Trend) == 0 {
			result.TrendGranularity = TrendGranularityDay
			return false, nil
		}
		startDate = result.Trend[0].Date
		endDate = result.Trend[len(result.Trend)-1].Date
	}

	spanDays := 1
	if startT, err := time.Parse("20060102", startDate); err == nil {
		if endT, err := time.Parse("20060102", endDate); err == nil {
			if diff := int(endT.Sub(startT)/(24*time.Hour)) + 1; diff > 1 {
				spanDays = diff
			}
		}
	}

	granularity := chooseTrendGranularity(spanDays)
	if granularity == TrendGranularityHour || granularity == TrendGranularity3Hour || granularity == TrendGranularity6Hour {
		if len(result.Trend) == 0 {
			result.TrendGranularity = granularity
			return false, nil
		}
		canUseSubDaily := filter.hasDetailFilters() || (result.Details.Coverage.SampleCount > 0 && result.Details.Coverage.LegacyRequestCount == 0)
		if !canUseSubDaily {
			granularity = TrendGranularityDay
		}
	}

	result.TrendGranularity = granularity

	switch granularity {
	case TrendGranularityHour:
		trend, err := statsAnalyticsSubDailyTrend(ctx, filter, 1)
		if err != nil {
			return false, err
		}
		result.Trend = trend
		return true, nil
	case TrendGranularity3Hour:
		trend, err := statsAnalyticsSubDailyTrend(ctx, filter, 3)
		if err != nil {
			return false, err
		}
		result.Trend = trend
		return true, nil
	case TrendGranularity6Hour:
		trend, err := statsAnalyticsSubDailyTrend(ctx, filter, 6)
		if err != nil {
			return false, err
		}
		result.Trend = trend
		return true, nil
	case TrendGranularityWeek, TrendGranularityMonth:
		if len(result.Trend) == 0 {
			return false, nil
		}
		trend, err := statsAnalyticsCoarseTrend(ctx, filter, result.Trend, granularity)
		if err != nil {
			return false, err
		}
		result.Trend = trend
		return true, nil
	default:
		for i := range result.Trend {
			result.Trend[i].Bucket = formatTrendDateDashed(result.Trend[i].Date)
		}
		return false, nil
	}
}

type statsHourlyTrendScanRow struct {
	Hour                string
	InputToken          int64
	OutputToken         int64
	InputCost           float64
	OutputCost          float64
	WaitTime            int64
	RequestSuccess      int64
	RequestFailed       int64
	CachedToken         int64
	CacheSampleCount    int64
	ObservedCachedToken *int64
	RatioSampleCount    int64
	RatioInputToken     int64
	RatioCachedToken    int64
}

type statsTrendBucketAccum struct {
	date             string
	bucket           string
	metrics          StatsAnalyticsMetrics
	cacheSampleCount int64
	observedSum      int64
	ratioSampleCount int64
	ratioInputToken  int64
	ratioCachedToken int64
}

func (a *statsTrendBucketAccum) addMetrics(m StatsAnalyticsMetrics) {
	a.metrics.InputToken += m.InputToken
	a.metrics.OutputToken += m.OutputToken
	a.metrics.InputCost += m.InputCost
	a.metrics.OutputCost += m.OutputCost
	a.metrics.WaitTime += m.WaitTime
	a.metrics.RequestSuccess += m.RequestSuccess
	a.metrics.RequestFailed += m.RequestFailed
	a.metrics.CachedToken += m.CachedToken
}

func (a *statsTrendBucketAccum) toTrendPoint() StatsAnalyticsTrendPoint {
	var observedPtr *int64
	if a.cacheSampleCount > 0 {
		v := a.observedSum
		observedPtr = &v
	}
	metrics := a.metrics
	applyStatsCacheCoverage(&metrics, statsCacheCoverageRow{
		SampleCount:      a.cacheSampleCount,
		CachedToken:      observedPtr,
		InputToken:       a.ratioInputToken,
		RatioSampleCount: a.ratioSampleCount,
		RatioCachedToken: a.ratioCachedToken,
	})
	return StatsAnalyticsTrendPoint{
		Date:                  a.date,
		Bucket:                a.bucket,
		StatsAnalyticsMetrics: metrics,
	}
}

const subDailyCacheCoverageSelect = "" +
	"COUNT(cache_read_token) AS cache_sample_count," +
	"SUM(cache_read_token) AS observed_cached_token," +
	"COUNT(CASE WHEN cache_read_token IS NOT NULL AND cache_read_input_token IS NOT NULL THEN 1 END) AS ratio_sample_count," +
	"COALESCE(SUM(CASE WHEN cache_read_token IS NOT NULL AND cache_read_input_token IS NOT NULL THEN cache_read_input_token ELSE 0 END),0) AS ratio_input_token," +
	"COALESCE(SUM(CASE WHEN cache_read_token IS NOT NULL AND cache_read_input_token IS NOT NULL THEN cache_read_token ELSE 0 END),0) AS ratio_cached_token"

func statsAnalyticsSubDailyTrend(ctx context.Context, filter StatsAnalyticsFilter, step int) ([]StatsAnalyticsTrendPoint, error) {
	var rows []statsHourlyTrendScanRow
	if err := metadataQuery(ctx, filter, true).
		Select("hour," + metadataAnalyticsSelect + "," + subDailyCacheCoverageSelect).
		Group("hour").Order("hour").Scan(&rows).Error; err != nil {
		return nil, err
	}

	buckets := make(map[string]*statsTrendBucketAccum, len(rows))
	for _, row := range rows {
		startedAt, err := time.Parse(time.RFC3339, row.Hour)
		if err != nil {
			return nil, fmt.Errorf("invalid request hour %q: %w", row.Hour, err)
		}
		bucketHour := (startedAt.Hour() / step) * step
		bucketKey := fmt.Sprintf("%04d-%02d-%02dT%02d:00", startedAt.Year(), int(startedAt.Month()), startedAt.Day(), bucketHour)
		dateKey := fmt.Sprintf("%04d%02d%02d", startedAt.Year(), int(startedAt.Month()), startedAt.Day())

		acc, ok := buckets[bucketKey]
		if !ok {
			acc = &statsTrendBucketAccum{date: dateKey, bucket: bucketKey}
			buckets[bucketKey] = acc
		}
		acc.addMetrics(StatsAnalyticsMetrics{
			InputToken:     row.InputToken,
			OutputToken:    row.OutputToken,
			InputCost:      row.InputCost,
			OutputCost:     row.OutputCost,
			WaitTime:       row.WaitTime,
			RequestSuccess: row.RequestSuccess,
			RequestFailed:  row.RequestFailed,
			CachedToken:    row.CachedToken,
		})
		if row.CacheSampleCount > 0 {
			acc.cacheSampleCount += row.CacheSampleCount
			if row.ObservedCachedToken != nil {
				acc.observedSum += *row.ObservedCachedToken
			}
		}
		acc.ratioSampleCount += row.RatioSampleCount
		acc.ratioInputToken += row.RatioInputToken
		acc.ratioCachedToken += row.RatioCachedToken
	}

	out := make([]StatsAnalyticsTrendPoint, 0, len(buckets))
	for _, acc := range buckets {
		out = append(out, acc.toTrendPoint())
	}
	slices.SortFunc(out, func(a, b StatsAnalyticsTrendPoint) int {
		return cmp.Compare(a.Bucket, b.Bucket)
	})
	return out, nil
}

func coarseBucketForDate(date string, granularity string) (string, string, error) {
	if granularity == TrendGranularityMonth {
		if len(date) != 8 {
			return "", "", fmt.Errorf("invalid trend date %q", date)
		}
		return date[:6] + "01", date[:4] + "-" + date[4:6], nil
	}
	t, err := time.Parse("20060102", date)
	if err != nil {
		return "", "", fmt.Errorf("invalid trend date %q: %w", date, err)
	}
	weekday := (int(t.Weekday()) + 6) % 7 // Monday=0 .. Sunday=6
	monday := t.AddDate(0, 0, -weekday)
	return monday.Format("20060102"), monday.Format("2006-01-02"), nil
}

func statsAnalyticsCoarseTrend(ctx context.Context, filter StatsAnalyticsFilter, daily []StatsAnalyticsTrendPoint, granularity string) ([]StatsAnalyticsTrendPoint, error) {
	var cacheRows []statsCacheCoverageRow
	if err := metadataQuery(ctx, filter, true).Where("cache_read_token IS NOT NULL").
		Select("date AS name," + statsCacheCoverageSelect).Group("date").Scan(&cacheRows).Error; err != nil {
		return nil, err
	}
	cacheByDate := make(map[string]statsCacheCoverageRow, len(cacheRows))
	for _, row := range cacheRows {
		cacheByDate[row.Name] = row
	}

	buckets := make(map[string]*statsTrendBucketAccum)
	for _, point := range daily {
		bucketDate, bucketKey, err := coarseBucketForDate(point.Date, granularity)
		if err != nil {
			return nil, err
		}
		acc, ok := buckets[bucketKey]
		if !ok {
			acc = &statsTrendBucketAccum{date: bucketDate, bucket: bucketKey}
			buckets[bucketKey] = acc
		}
		acc.addMetrics(point.StatsAnalyticsMetrics)
		if cacheRow, ok := cacheByDate[point.Date]; ok && cacheRow.SampleCount > 0 {
			acc.cacheSampleCount += cacheRow.SampleCount
			if cacheRow.CachedToken != nil {
				acc.observedSum += *cacheRow.CachedToken
			}
			acc.ratioSampleCount += cacheRow.RatioSampleCount
			acc.ratioInputToken += cacheRow.InputToken
			acc.ratioCachedToken += cacheRow.RatioCachedToken
		}
	}

	out := make([]StatsAnalyticsTrendPoint, 0, len(buckets))
	for _, acc := range buckets {
		out = append(out, acc.toTrendPoint())
	}
	slices.SortFunc(out, func(a, b StatsAnalyticsTrendPoint) int {
		return cmp.Compare(a.Bucket, b.Bucket)
	})
	return out, nil
}
