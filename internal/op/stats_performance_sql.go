package op

import (
	"strings"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

// MySQL 5.x 没有窗口函数，沿用有界内存的排序扫描，不退回逐分组查询。
func legacyMySQL(conn *gorm.DB) bool {
	dialect, ok := conn.Dialector.(*mysql.Dialector)
	return ok && strings.HasPrefix(dialect.ServerVersion, "5.")
}

// 首个累计占比达到 p 的值即第 ceil(p*N) 个样本，重复值也适用。
// 不符合 TTFT 或速度条件的样本单独分区，NULL 不参与对应的计数与分位数。
const metadataPerformanceSQL = `SELECT name, COUNT(*) AS sample_count, SUM(cache_write_token) AS cache_write_token, ` + metadataTotalsSelect + `,
	MIN(CASE WHEN duration_cdf >= 0.50 THEN total_duration_ms END) AS duration_p50,
	MIN(CASE WHEN duration_cdf >= 0.95 THEN total_duration_ms END) AS duration_p95,
	COUNT(first_ms) AS first_count,
	MIN(CASE WHEN first_cdf >= 0.50 THEN first_ms END) AS first_p50,
	MIN(CASE WHEN first_cdf >= 0.95 THEN first_ms END) AS first_p95,
	COUNT(speed) AS speed_count,
	MIN(CASE WHEN speed_cdf >= 0.50 THEN speed END) AS speed_p50,
	MIN(CASE WHEN speed_cdf >= 0.95 THEN speed END) AS speed_p95,
	SUM(CASE WHEN speed IS NOT NULL THEN output_token END) AS speed_tokens,
	SUM(CASE WHEN speed IS NOT NULL THEN total_duration_ms - first_ms END) AS speed_duration
FROM (
	SELECT samples.*,
		CUME_DIST() OVER (PARTITION BY name ORDER BY total_duration_ms) AS duration_cdf,
		CUME_DIST() OVER (PARTITION BY name, (first_ms IS NULL) ORDER BY first_ms) AS first_cdf,
		CUME_DIST() OVER (PARTITION BY name, (speed IS NULL) ORDER BY speed) AS speed_cdf
	FROM (?) AS samples
) AS ranked
GROUP BY name ORDER BY name`

// 每个维度一次查询，同时返回全部分组的总量和性能指标。只传输聚合结果。
func metadataPerformanceGroups(conn *gorm.DB, f StatsAnalyticsFilter, dimension string) ([]StatsDetailBreakdown, error) {
	samples := metadataQueryOn(conn, f, true).Select(dimension + ` AS name,
		input_token, output_token, input_cost, output_cost, cache_write_token, success, total_duration_ms,
		CASE WHEN ` + metadataTTFTFilter + ` THEN ttft_ms END AS first_ms,
		CASE WHEN ` + metadataSpeedFilter + ` THEN ` + metadataSpeedExpr + ` END AS speed`)
	var rows []struct {
		StatsDetailBreakdown
		DurationP50, DurationP95   *float64
		FirstCount, SpeedCount     int64
		FirstP50, FirstP95         *float64
		SpeedP50, SpeedP95         *float64
		SpeedTokens, SpeedDuration float64
	}
	if err := conn.Raw(metadataPerformanceSQL, samples).Scan(&rows).Error; err != nil {
		return nil, err
	}
	groups := make([]StatsDetailBreakdown, len(rows))
	for i, row := range rows {
		group := &groups[i]
		*group = row.StatsDetailBreakdown
		group.TotalDurationMS = StatsDistribution{SampleCount: row.SampleCount, P50: row.DurationP50, P95: row.DurationP95}
		group.TTFTMS = StatsDistribution{SampleCount: row.FirstCount, P50: row.FirstP50, P95: row.FirstP95}
		speed := &group.StreamOutputTokensPerSecond
		speed.StatsDistribution = StatsDistribution{SampleCount: row.SpeedCount, P50: row.SpeedP50, P95: row.SpeedP95}
		if row.SpeedCount > 0 {
			speed.Value = new(1000 * row.SpeedTokens / row.SpeedDuration)
		}
	}
	return groups, nil
}
