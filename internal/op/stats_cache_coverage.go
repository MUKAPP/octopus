package op

import "context"

// Cache ratios use only requests whose upstream explicitly reported cache reads.
// Daily aggregate zeroes cannot distinguish an uncached request from missing usage.
type statsCacheCoverageRow struct {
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

func statsAnalyticsCacheCoverage(ctx context.Context, filter StatsAnalyticsFilter, result *StatsAnalyticsResponse, includeTrend bool) error {
	var summary statsCacheCoverageRow
	if err := metadataQuery(ctx, filter, true).Where("cache_read_token IS NOT NULL").Select(statsCacheCoverageSelect).Scan(&summary).Error; err != nil {
		return err
	}
	applyStatsCacheCoverage(&result.Summary, summary)
	type coverageGroup struct {
		selectColumns string
		groupColumns  string
		targets       map[statsUsageEntityKey]*StatsAnalyticsMetrics
	}
	groups := make([]coverageGroup, 0, 5)
	if includeTrend {
		trendGroup := coverageGroup{"date AS name", "date", make(map[statsUsageEntityKey]*StatsAnalyticsMetrics, len(result.Trend))}
		for i := range result.Trend {
			trendGroup.targets[statsUsageEntityKey{Name: result.Trend[i].Date}] = &result.Trend[i].StatsAnalyticsMetrics
		}
		groups = append(groups, trendGroup)
	}
	modelGroup := coverageGroup{"request_model_name AS name", "request_model_name", make(map[statsUsageEntityKey]*StatsAnalyticsMetrics, len(result.ByModel))}
	for i := range result.ByModel {
		modelGroup.targets[statsUsageEntityKey{Name: result.ByModel[i].Name}] = &result.ByModel[i].StatsAnalyticsMetrics
	}
	actualModelGroup := coverageGroup{"actual_model_name AS name", "actual_model_name", make(map[statsUsageEntityKey]*StatsAnalyticsMetrics, len(result.ByActualModel))}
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
	for _, group := range groups {
		var rows []statsCacheCoverageRow
		if err := metadataQuery(ctx, filter, true).Where("cache_read_token IS NOT NULL").Select(group.selectColumns + "," + statsCacheCoverageSelect).Group(group.groupColumns).Scan(&rows).Error; err != nil {
			return err
		}
		for _, row := range rows {
			if target := group.targets[statsUsageEntityKey{ID: row.ID, Name: row.Name}]; target != nil {
				applyStatsCacheCoverage(target, row)
			}
		}
	}
	return nil
}
