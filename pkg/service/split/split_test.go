package split

import (
	"fmt"
	"io"
	"math"
	"testing"

	"github.com/qingyangcx/feature-flag/pkg/constant"
	"github.com/qingyangcx/feature-flag/pkg/logger"
	"github.com/qingyangcx/feature-flag/pkg/model"

	"github.com/sirupsen/logrus"
)

const testFeatureID uint64 = 1

func newValue(id uint64, value string, traffic uint32, whitelist ...string) *model.FeatureValue {
	featureID := testFeatureID
	set := make(map[string]struct{}, len(whitelist))
	for _, identity := range whitelist {
		set[identity] = struct{}{}
	}
	return &model.FeatureValue{
		ID:           id,
		FeatureID:    &featureID,
		Value:        value,
		Traffic:      &traffic,
		Whitelist:    whitelist,
		WhitelistSet: set,
	}
}

// newFeature builds a feature the way the cache does. The first value is the default.
func newFeature(seed uint32, blacklist []string, values ...*model.FeatureValue) *model.Feature {
	set := make(map[string]struct{}, len(blacklist))
	for _, identity := range blacklist {
		set[identity] = struct{}{}
	}
	return &model.Feature{
		ID:            testFeatureID,
		Blacklist:     blacklist,
		BlacklistSet:  set,
		FeatureValues: values,
		DefaultValue:  values[0],
		Seed:          seed,
	}
}

func TestSplitOne(t *testing.T) {
	tests := []struct {
		name     string
		identity string
		feature  *model.Feature
		want     model.SplitValue
	}{
		{
			// All traffic goes to "on", so "off" can only come from the blacklist.
			name:     "blacklist returns default value",
			identity: "blocked",
			feature:  newFeature(1, []string{"blocked"}, newValue(10, "off", 0), newValue(11, "on", 1000)),
			want: model.SplitValue{FeatureID: testFeatureID, ValueID: 10, Value: "off",
				Reason: "hit blacklist=[blocked]", ReasonType: constant.ReasonTypeBlacklist},
		},
		{
			name:     "blacklist takes priority over whitelist",
			identity: "both",
			feature:  newFeature(1, []string{"both"}, newValue(10, "off", 0), newValue(11, "on", 1000, "both")),
			want: model.SplitValue{FeatureID: testFeatureID, ValueID: 10, Value: "off",
				Reason: "hit blacklist=[both]", ReasonType: constant.ReasonTypeBlacklist},
		},
		{
			// "on" has no traffic, so it can only come from the whitelist.
			name:     "whitelist returns its value",
			identity: "tester",
			feature:  newFeature(1, nil, newValue(10, "off", 1000), newValue(11, "on", 0, "tester")),
			want: model.SplitValue{FeatureID: testFeatureID, ValueID: 11, Value: "on",
				Reason: "hit whitelist=[tester]", ReasonType: constant.ReasonTypeWhitelist},
		},
		{
			name:     "hash returns the value that owns the bucket",
			identity: "user",
			feature:  newFeature(1, nil, newValue(10, "off", 0), newValue(11, "on", 1000)),
			want: model.SplitValue{FeatureID: testFeatureID, ValueID: 11, Value: "on",
				Reason: "hit by hash", ReasonType: constant.ReasonTypeHash},
		},
		{
			name:     "no traffic falls back to default value",
			identity: "user",
			feature:  newFeature(1, nil, newValue(10, "off", 0), newValue(11, "on", 0)),
			want: model.SplitValue{FeatureID: testFeatureID, ValueID: 10, Value: "off",
				Reason: "hit nothing"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NewSplitService().SplitOne(tt.identity, tt.feature)
			if got == nil {
				t.Fatal("SplitOne() = nil")
			}
			if *got != tt.want {
				t.Errorf("SplitOne() = %+v, want %+v", *got, tt.want)
			}
		})
	}
}

func TestSplitOneInvalidFeature(t *testing.T) {
	tests := []struct {
		name    string
		feature *model.Feature
	}{
		{"nil feature", nil},
		{"nil default value", &model.Feature{FeatureValues: []*model.FeatureValue{newValue(10, "on", 1000)}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NewSplitService().SplitOne("user", tt.feature); got != nil {
				t.Errorf("SplitOne() = %+v, want nil", *got)
			}
		})
	}
}

func TestSplitOneDeterministic(t *testing.T) {
	service := NewSplitService()
	// Two separate but equal features: the result must depend only on identity and seed.
	first := newFeature(42, nil, newValue(10, "a", 600), newValue(11, "b", 400))
	second := newFeature(42, nil, newValue(10, "a", 600), newValue(11, "b", 400))
	for i := 0; i < 1000; i++ {
		identity := fmt.Sprintf("user-%d", i)
		want := *service.SplitOne(identity, first)
		if got := *service.SplitOne(identity, second); got != want {
			t.Fatalf("identity %s: got %+v, then %+v", identity, want, got)
		}
	}
}

func TestSplitOneTrafficRatio(t *testing.T) {
	const identities = 100000
	const tolerance = 0.01

	tests := []struct {
		name    string
		feature *model.Feature
		want    map[string]float64 // share by value, "" is the fallback to default
	}{
		{
			name:    "600/400",
			feature: newFeature(42, nil, newValue(10, "a", 600), newValue(11, "b", 400)),
			want:    map[string]float64{"a": 0.6, "b": 0.4},
		},
		{
			name:    "three values",
			feature: newFeature(42, nil, newValue(10, "a", 500), newValue(11, "b", 300), newValue(12, "c", 200)),
			want:    map[string]float64{"a": 0.5, "b": 0.3, "c": 0.2},
		},
		{
			name:    "unallocated traffic falls back",
			feature: newFeature(42, nil, newValue(10, "a", 100), newValue(11, "b", 200)),
			want:    map[string]float64{"a": 0.1, "b": 0.2, "": 0.7},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewSplitService()
			counts := make(map[string]int)
			for i := 0; i < identities; i++ {
				got := service.SplitOne(fmt.Sprintf("user-%d", i), tt.feature)
				if got.ReasonType == constant.ReasonTypeHash {
					counts[got.Value]++
				} else {
					counts[""]++
				}
			}
			for _, value := range []string{"a", "b", "c", ""} {
				share := float64(counts[value]) / identities
				if math.Abs(share-tt.want[value]) > tolerance {
					t.Errorf("value %q: share = %.4f, want %.2f within %.2f", value, share, tt.want[value], tolerance)
				}
			}
		})
	}
}

func TestSplitOneSeedChangesAssignment(t *testing.T) {
	const identities = 10000
	service := NewSplitService()
	first := newFeature(1, nil, newValue(10, "a", 500), newValue(11, "b", 500))
	second := newFeature(2, nil, newValue(10, "a", 500), newValue(11, "b", 500))
	changed := 0
	for i := 0; i < identities; i++ {
		identity := fmt.Sprintf("user-%d", i)
		if service.SplitOne(identity, first).Value != service.SplitOne(identity, second).Value {
			changed++
		}
	}
	// Independent 50/50 splits disagree on about half of the identities.
	if share := float64(changed) / identities; math.Abs(share-0.5) > 0.05 {
		t.Errorf("share of changed assignments = %.4f, want about 0.5", share)
	}
}

func TestSplitAll(t *testing.T) {
	// SplitAll logs the features it skips.
	previous := logger.Logger
	logger.Logger = logrus.New()
	logger.Logger.SetOutput(io.Discard)
	t.Cleanup(func() { logger.Logger = previous })

	tests := []struct {
		name     string
		features map[uint64]*model.Feature
		want     int
	}{
		{"no features", nil, 0},
		{"all valid", map[uint64]*model.Feature{
			1: newFeature(1, nil, newValue(10, "a", 1000)),
			2: newFeature(2, nil, newValue(20, "b", 1000)),
		}, 2},
		{"feature without default is skipped", map[uint64]*model.Feature{
			1: newFeature(1, nil, newValue(10, "a", 1000)),
			2: {ID: 2},
		}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NewSplitService().SplitAll("user", tt.features)
			if len(got) != tt.want {
				t.Errorf("SplitAll() returned %d values, want %d", len(got), tt.want)
			}
		})
	}
}
