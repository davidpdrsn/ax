package weather

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"
)

// forecastURL asks DMI's open data API for the newest HARMONIE DINI forecast
// at a point in central Copenhagen. It needs no API key. Both parameters are
// running totals in mm since the model run started: all precipitation, and
// the solid part of it (snow, graupel and hail).
const forecastURL = "https://opendataapi.dmi.dk/v1/forecastedr/collections/harmonie_dini_sf/position" +
	"?coords=POINT(12.5683%2055.6761)" +
	"&parameter-name=total-precipitation,time-integral-of-total-solid-precipitation-flux" +
	"&crs=crs84&f=GeoJSON"

// step is one hourly step of a forecast, with the precipitation that has
// fallen since the model run started. The first step is the time of the
// run.
type step struct {
	at      time.Time
	totalMM float64
	solidMM float64
}

func fetchSteps(ctx context.Context) ([]step, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, forecastURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching the DMI forecast: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the DMI forecast: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching the DMI forecast: %s: %.500s", resp.Status, body)
	}
	return parseSteps(body)
}

func parseSteps(body []byte) ([]step, error) {
	var doc struct {
		Features []struct {
			Properties struct {
				Step  time.Time `json:"step"`
				Total float64   `json:"total-precipitation"`
				Solid float64   `json:"time-integral-of-total-solid-precipitation-flux"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("parsing the DMI forecast: %w", err)
	}
	if len(doc.Features) < 2 {
		return nil, fmt.Errorf("the DMI forecast has %d steps, want at least 2", len(doc.Features))
	}
	steps := make([]step, len(doc.Features))
	for i, f := range doc.Features {
		p := f.Properties
		steps[i] = step{at: p.Step, totalMM: p.Total, solidMM: p.Solid}
	}
	slices.SortFunc(steps, func(a, b step) int { return a.at.Compare(b.at) })
	return steps, nil
}
