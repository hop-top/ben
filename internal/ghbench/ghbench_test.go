package ghbench

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validItem() Item {
	return Item{
		SourceID: "101", Title: "t", URL: "https://x/1", Author: "a",
		State: "Open", Timestamp: "2026-03-25T14:12:00Z", Labels: []string{"q"},
	}
}

func TestItemValid(t *testing.T) {
	assert.True(t, validItem().Valid())

	for name, mutate := range map[string]func(*Item){
		"source_id": func(i *Item) { i.SourceID = "" },
		"title":     func(i *Item) { i.Title = "" },
		"url":       func(i *Item) { i.URL = "" },
		"author":    func(i *Item) { i.Author = "" },
		"state":     func(i *Item) { i.State = "" },
		"timestamp": func(i *Item) { i.Timestamp = "" },
		"labels":    func(i *Item) { i.Labels = nil },
	} {
		it := validItem()
		mutate(&it)
		assert.False(t, it.Valid(), name)
	}
}

func TestItemValidAllowsEmptyLabelList(t *testing.T) {
	it := validItem()
	it.Labels = []string{}
	assert.True(t, it.Valid())
}

func TestDecodeResultRejectsMissingMetric(t *testing.T) {
	_, err := DecodeResult([]byte(`{"mode":"fixtures","pages_scraped":1,"items":[],"metrics":{"items_count":0}}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "latency_ms")
}

func TestDecodeResultRoundTrip(t *testing.T) {
	raw := `{"mode":"fixtures","pages_scraped":3,"items":[],"metrics":{` +
		`"items_count":9,"latency_ms":1,"schema_match_rate":1,"token_input":2,"token_output":3,` +
		`"token_total":5,"map_created":3,"map_reused":0,"cache_hit_rate":0}}`
	res, err := DecodeResult([]byte(raw))
	require.NoError(t, err)
	assert.Equal(t, 3, res.PagesScraped)
	assert.Equal(t, 5.0, res.Metrics["token_total"])
}

func TestDecodeResultOptionalMetricsPassThrough(t *testing.T) {
	raw := `{"mode":"fixtures","pages_scraped":1,"items":[],"metrics":{` +
		`"items_count":9,"latency_ms":1,"schema_match_rate":1,"token_input":2,"token_output":3,` +
		`"token_total":5,"map_created":3,"map_reused":0,"cache_hit_rate":0,"map_family_reused":1}}`
	res, err := DecodeResult([]byte(raw))
	require.NoError(t, err)
	assert.Equal(t, 1.0, res.Metrics["map_family_reused"])
}

func TestDirectionsMarksCostMetricsLower(t *testing.T) {
	d := Directions()
	for _, k := range []string{"latency_ms", "token_input", "token_output", "token_total"} {
		assert.Equal(t, "lower", d[k], k)
	}
	_, declared := d["schema_match_rate"]
	assert.False(t, declared)
}
