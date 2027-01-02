package op

import "strings"

// A group's subsequence of a globally sorted metric is itself sorted. Only the
// two nearest ranks need to be retained, even for an all-time report.
func observeMetadataRank(dist *StatsDistribution, rank int64, value float64) {
	if rank == metadataRank(dist.SampleCount, 0.5) {
		dist.P50 = new(value)
	}
	if rank == metadataRank(dist.SampleCount, 0.95) {
		dist.P95 = new(value)
	}
}

type metadataRanks struct {
	*StatsPerformance
	durationRank, ttftRank, speedRank int64
	tokens, elapsed                   int64
}

func scanMetadataPerformance(query metadataQueryBuilder, out *StatsAnalyticsDetails) error {
	for _, row := range out.ByStream {
		out.Performance.TotalDurationMS.SampleCount += row.SampleCount
	}
	if out.Performance.TotalDurationMS.SampleCount == 0 {
		return nil
	}

	dims := out.breakdowns()
	columns := make([]string, len(dims))
	names := make([]string, len(dims))
	dest := make([]any, len(dims))
	groups := make([]map[string]*metadataRanks, len(dims))
	conn := query()
	for i, dim := range dims {
		columns[i] = dim.scanExpression(conn)
		dest[i] = &names[i]
		groups[i] = make(map[string]*metadataRanks, len(*dim.rows))
		for j := range *dim.rows {
			row := &(*dim.rows)[j]
			row.TotalDurationMS.SampleCount = row.SampleCount
			groups[i][row.Name] = &metadataRanks{StatsPerformance: &row.StatsPerformance}
		}
	}
	overall := &metadataRanks{StatsPerformance: &out.Performance}
	groupColumns := strings.Join(columns, ",")
	var value float64
	dest = append(dest, &value)
	scan := func(expression, filter, extra string, observe func(*metadataRanks), fields ...any) error {
		q := query()
		if filter != "" {
			q = q.Where(filter)
		}
		rows, err := q.Select(groupColumns + "," + expression + extra).Order(expression + " ASC").Rows()
		if err != nil {
			return err
		}
		defer rows.Close()
		args := append(dest, fields...)
		for rows.Next() {
			if err := rows.Scan(args...); err != nil {
				return err
			}
			observe(overall)
			for i, name := range names {
				observe(groups[i][name])
			}
		}
		return rows.Err()
	}

	// Duration covers every request. Count the eligible TTFT and speed samples
	// here instead of re-evaluating both predicates in every GROUP BY.
	var hasTTFT, hasSpeed bool
	if err := scan("total_duration_ms", "", ",("+metadataTTFTFilter+"),("+metadataSpeedFilter+")", func(g *metadataRanks) {
		g.durationRank++
		observeMetadataRank(&g.TotalDurationMS, g.durationRank, value)
		if hasTTFT {
			g.TTFTMS.SampleCount++
		}
		if hasSpeed {
			g.StreamOutputTokensPerSecond.SampleCount++
		}
	}, &hasTTFT, &hasSpeed); err != nil || out.Performance.TTFTMS.SampleCount == 0 {
		return err
	}
	if err := scan("ttft_ms", metadataTTFTFilter, "", func(g *metadataRanks) {
		g.ttftRank++
		observeMetadataRank(&g.TTFTMS, g.ttftRank, value)
	}); err != nil || out.Performance.StreamOutputTokensPerSecond.SampleCount == 0 {
		return err
	}
	var tokens, elapsed int64
	return scan(metadataSpeedExpr, metadataSpeedFilter, ",output_token,total_duration_ms - ttft_ms", func(g *metadataRanks) {
		g.speedRank++
		g.tokens += tokens
		g.elapsed += elapsed
		speed := &g.StreamOutputTokensPerSecond
		observeMetadataRank(&speed.StatsDistribution, g.speedRank, value)
		if g.speedRank == speed.SampleCount {
			speed.Value = new(1000 * float64(g.tokens) / float64(g.elapsed))
		}
	}, &tokens, &elapsed)
}
