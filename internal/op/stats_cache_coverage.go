package op

import (
	"context"
	"fmt"
	"strings"

	"github.com/bestruirui/octopus/internal/db"
)

// Cache ratios use only requests whose upstream explicitly reported cache reads.
// Daily aggregate zeroes cannot distinguish an uncached request from missing usage.
type statsCacheCoverageRow struct {
	GroupIndex       int
	ID               int
	Name             string
	SampleCount      int64
	CachedToken      *int64
	InputToken       int64
	RatioSampleCount int64
	RatioCachedToken int64
}

const statsCacheCoverageSelect = "COUNT(*) AS sample_count,SUM(cache_read_token) AS cached_token," +
	"COUNT(cache_read_input_token) AS ratio_sample_count,COALESCE(SUM(cache_read_input_token),0) AS input_token," +
	"COALESCE(SUM(CASE WHEN cache_read_input_token IS NOT NULL THEN cache_read_token ELSE 0 END),0) AS ratio_cached_token"

func applyStatsCacheCoverage(target *StatsAnalyticsMetrics, row statsCacheCoverageRow) {
	target.ObservedCachedToken = row.CachedToken
	target.CacheReadSampleCount = row.SampleCount
	target.CacheRatioSampleCount = row.RatioSampleCount
	if row.RatioSampleCount > 0 && row.InputToken > 0 {
		value := float64(row.RatioCachedToken) / float64(row.InputToken) * 100
		target.CacheReadRatio = &value
	}
}

type coverageGroup struct {
	selectColumns string
	groupColumns  string
	targets       map[statsUsageEntityKey]*StatsAnalyticsMetrics
}

func statsAnalyticsCacheCoverage(ctx context.Context, filter StatsAnalyticsFilter, result *StatsAnalyticsResponse, includeTrend bool) error {
	groups := []coverageGroup{{"0 AS id,'' AS name", "", map[statsUsageEntityKey]*StatsAnalyticsMetrics{{}: &result.Summary}}}
	if includeTrend {
		trendGroup := coverageGroup{"0 AS id,date AS name", "date", make(map[statsUsageEntityKey]*StatsAnalyticsMetrics, len(result.Trend))}
		for i := range result.Trend {
			trendGroup.targets[statsUsageEntityKey{Name: result.Trend[i].Date}] = &result.Trend[i].StatsAnalyticsMetrics
		}
		groups = append(groups, trendGroup)
	}
	modelGroup := coverageGroup{"0 AS id,request_model_name AS name", "request_model_name", make(map[statsUsageEntityKey]*StatsAnalyticsMetrics, len(result.ByModel))}
	for i := range result.ByModel {
		modelGroup.targets[statsUsageEntityKey{Name: result.ByModel[i].Name}] = &result.ByModel[i].StatsAnalyticsMetrics
	}
	actualModelGroup := coverageGroup{"0 AS id,actual_model_name AS name", "actual_model_name", make(map[statsUsageEntityKey]*StatsAnalyticsMetrics, len(result.ByActualModel))}
	for i := range result.ByActualModel {
		actualModelGroup.targets[statsUsageEntityKey{Name: result.ByActualModel[i].Name}] = &result.ByActualModel[i].StatsAnalyticsMetrics
	}
	apiKeyGroup := coverageGroup{"api_key_id AS id,api_key_name AS name", "api_key_id,api_key_name", make(map[statsUsageEntityKey]*StatsAnalyticsMetrics, len(result.ByAPIKey))}
	for i := range result.ByAPIKey {
		apiKeyGroup.targets[statsUsageEntityKey{ID: result.ByAPIKey[i].ID, Name: result.ByAPIKey[i].Name}] = &result.ByAPIKey[i].StatsAnalyticsMetrics
	}
	channelGroup := coverageGroup{"channel_id AS id,channel_name AS name", "channel_id,channel_name", make(map[statsUsageEntityKey]*StatsAnalyticsMetrics, len(result.ByChannel))}
	for i := range result.ByChannel {
		channelGroup.targets[statsUsageEntityKey{ID: result.ByChannel[i].ID, Name: result.ByChannel[i].Name}] = &result.ByChannel[i].StatsAnalyticsMetrics
	}
	groups = append(groups, modelGroup, actualModelGroup, apiKeyGroup, channelGroup)
	if db.GetDB().Dialector.Name() == "sqlite" {
		return sqliteCacheCoverage(ctx, filter, groups)
	}
	for _, group := range groups {
		var rows []statsCacheCoverageRow
		q := metadataQuery(ctx, filter, true).Where("cache_read_token IS NOT NULL").Select(group.selectColumns + "," + statsCacheCoverageSelect)
		if group.groupColumns != "" {
			q = q.Group(group.groupColumns)
		}
		if err := q.Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			group.apply(row)
		}
	}
	return nil
}

func (g coverageGroup) apply(row statsCacheCoverageRow) {
	if target := g.targets[statsUsageEntityKey{ID: row.ID, Name: row.Name}]; target != nil {
		applyStatsCacheCoverage(target, row)
	}
}

// Group the matched requests once. Each rollup sums the observed and paired
// samples separately; averaging the ratios would give small groups too much weight.
func sqliteCacheCoverage(ctx context.Context, filter StatsAnalyticsFilter, groups []coverageGroup) error {
	const sums = "SUM(sample_count) AS sample_count,SUM(cached_token) AS cached_token," +
		"SUM(ratio_sample_count) AS ratio_sample_count,SUM(input_token) AS input_token,SUM(ratio_cached_token) AS ratio_cached_token"
	var keys, selects []string
	for i, group := range groups {
		part := fmt.Sprintf("SELECT %d AS group_index,%s,%s FROM coverage", i, group.selectColumns, sums)
		if group.groupColumns != "" {
			keys = append(keys, group.groupColumns)
			part += " GROUP BY " + group.groupColumns
		}
		selects = append(selects, part)
	}
	columns := strings.Join(keys, ",")
	coverage := metadataQuery(ctx, filter, true).Where("cache_read_token IS NOT NULL").
		Select(columns + "," + statsCacheCoverageSelect).Group(columns)
	var rows []statsCacheCoverageRow
	if err := db.GetDB().WithContext(ctx).Raw("WITH coverage AS (?) "+strings.Join(selects, " UNION ALL "), coverage).Scan(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		groups[row.GroupIndex].apply(row)
	}
	return nil
}
