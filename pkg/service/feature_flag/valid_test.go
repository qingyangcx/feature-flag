package feature_flag

import (
	"math"
	"testing"

	"github.com/qingyangcx/feature-flag/pkg/constant"
	"github.com/qingyangcx/feature-flag/pkg/model"
)

func ptr[T any](v T) *T {
	return &v
}

func newValue(id uint64, value string, traffic uint32, whitelist ...string) *model.FeatureValue {
	return &model.FeatureValue{ID: id, Value: value, Traffic: &traffic, Whitelist: whitelist}
}

func newDefaultValue(id uint64, value string, traffic uint32) *model.FeatureValue {
	featureValue := newValue(id, value, traffic)
	featureValue.Default = ptr(true)
	return featureValue
}

func newFeature(values ...*model.FeatureValue) *model.Feature {
	return &model.Feature{Name: "demo", Key: "demo_key", FeatureValues: values}
}

func checkError(t *testing.T, got, want model.Error) {
	t.Helper()
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestValidateFeatureCreate(t *testing.T) {
	tests := []struct {
		name    string
		feature *model.Feature
		want    model.Error
	}{
		{
			name:    "valid with traffic at the limit",
			feature: newFeature(newDefaultValue(0, "a", 600), newValue(0, "b", 400)),
		},
		{
			name:    "valid with traffic below the limit",
			feature: newFeature(newDefaultValue(0, "a", 100)),
		},
		{
			name:    "empty name",
			feature: &model.Feature{Key: "demo_key", FeatureValues: []*model.FeatureValue{newDefaultValue(0, "a", 1000)}},
			want:    model.Error{Code: constant.FeatureNameEmpty, Reason: "feature name empty"},
		},
		{
			name:    "empty key",
			feature: &model.Feature{Name: "demo", FeatureValues: []*model.FeatureValue{newDefaultValue(0, "a", 1000)}},
			want:    model.Error{Code: constant.FeatureKeyEmpty, Reason: "feature key empty"},
		},
		{
			name:    "no values",
			feature: newFeature(),
			want:    model.Error{Code: constant.FeatureValueNotExist, Reason: "feature values not exist"},
		},
		{
			name:    "no default value",
			feature: newFeature(newValue(0, "a", 600), newValue(0, "b", 400)),
			want:    model.Error{Code: constant.LackDefaultFeatureValue, Reason: "need mark one feature value default"},
		},
		{
			name:    "traffic over the limit",
			feature: newFeature(newDefaultValue(0, "a", 600), newValue(0, "b", 401)),
			want:    model.Error{Code: constant.TrafficOverflow, Reason: "total traffic=1001 exceeds limit=1000"},
		},
		// Known issues: the cases below record current behaviour, not intended behaviour.
		{
			// More than one default is accepted. The cache then uses the last one.
			name:    "known issue: several default values accepted",
			feature: newFeature(newDefaultValue(0, "a", 600), newDefaultValue(0, "b", 400)),
		},
		{
			// ValidateFeatureValueCreate rejects duplicates, this function does not.
			name:    "known issue: duplicate values accepted",
			feature: newFeature(newDefaultValue(0, "a", 600), newValue(0, "a", 400)),
		},
		{
			// The uint32 sum wraps around to 0 and passes the limit check.
			name:    "known issue: traffic sum wraps around",
			feature: newFeature(newDefaultValue(0, "a", math.MaxUint32), newValue(0, "b", 1)),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkError(t, ValidateFeatureCreate(tt.feature), tt.want)
		})
	}
}

func TestValidateFeatureCreateFillsDefault(t *testing.T) {
	feature := newFeature(newDefaultValue(0, "a", 600), newValue(0, "b", 400))
	checkError(t, ValidateFeatureCreate(feature), model.Error{})
	if got := feature.FeatureValues[1].Default; got == nil || *got {
		t.Errorf("missing default flag should be set to false, got %v", got)
	}
}

// Known issue: a value without traffic panics instead of returning an error.
// This records current behaviour. Change it when the validation is fixed.
func TestValidateFeatureCreateNilTrafficPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("expected a panic for nil traffic")
		}
	}()
	ValidateFeatureCreate(newFeature(&model.FeatureValue{Value: "a", Default: ptr(true)}))
}

func TestValidateTraffic(t *testing.T) {
	feature := newFeature(newDefaultValue(1, "a", 600), newValue(2, "b", 300))
	invalid := model.Error{Code: constant.Error, Reason: "invalid feature"}
	tests := []struct {
		name         string
		featureValue *model.FeatureValue
		feature      *model.Feature
		want         model.Error
	}{
		{name: "new traffic replaces old, at the limit", featureValue: newValue(2, "b", 400), feature: feature},
		{
			name:         "over the limit",
			featureValue: newValue(2, "b", 401),
			feature:      feature,
			want:         model.Error{Code: constant.TrafficOverflow, Reason: "total traffic=1001 exceeds limit=1000"},
		},
		{name: "nil feature value", feature: feature, want: invalid},
		{name: "nil feature", featureValue: newValue(2, "b", 400), want: invalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkError(t, ValidateTraffic(tt.featureValue, tt.feature), tt.want)
		})
	}
}

func TestValidateWhitelist(t *testing.T) {
	feature := newFeature(newValue(1, "a", 600, "alice"), newValue(2, "b", 400, "bob"))
	invalid := model.Error{Code: constant.Error, Reason: "invalid feature"}
	tests := []struct {
		name         string
		featureValue *model.FeatureValue
		feature      *model.Feature
		want         model.Error
	}{
		{name: "new identity", featureValue: newValue(2, "b", 400, "carol"), feature: feature},
		{name: "identity already on the same value", featureValue: newValue(2, "b", 400, "bob"), feature: feature},
		{name: "empty whitelist", featureValue: newValue(2, "b", 400), feature: feature},
		{
			name:         "identity on another value",
			featureValue: newValue(2, "b", 400, "bob", "alice"),
			feature:      feature,
			want:         model.Error{Code: constant.Error, Reason: "whitelist=alice conflicts,need remove"},
		},
		{name: "nil feature value", feature: feature, want: invalid},
		{name: "nil feature", featureValue: newValue(2, "b", 400), want: invalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkError(t, ValidateWhitelist(tt.featureValue, tt.feature), tt.want)
		})
	}
}

func TestValidateFeatureValueCreate(t *testing.T) {
	existing := newDefaultValue(1, "a", 600)
	existing.Whitelist = []string{"alice"}
	feature := newFeature(existing)
	notDefault := newValue(0, "b", 400)
	notDefault.Default = ptr(false)
	invalid := model.Error{Code: constant.Error, Reason: "feature or feature value invalid"}

	tests := []struct {
		name         string
		feature      *model.Feature
		featureValue *model.FeatureValue
		want         model.Error
	}{
		{name: "valid with traffic at the limit", feature: feature, featureValue: newValue(0, "b", 400, "bob")},
		{name: "valid with default set to false", feature: feature, featureValue: notDefault},
		{name: "nil feature", featureValue: newValue(0, "b", 400), want: invalid},
		{name: "nil feature value", feature: feature, want: invalid},
		{name: "nil traffic", feature: feature, featureValue: &model.FeatureValue{Value: "b"}, want: invalid},
		{
			name:         "second default value",
			feature:      feature,
			featureValue: newDefaultValue(0, "b", 400),
			want:         model.Error{Code: constant.Error, Reason: "can not create default value"},
		},
		{
			name:         "duplicate value",
			feature:      feature,
			featureValue: newValue(0, "a", 400),
			want:         model.Error{Code: constant.Error, Reason: "feature value=a already exists"},
		},
		{
			// Known issue: the reason reports the traffic before the new value
			// is added (600), not the total that exceeds the limit (1001).
			name:         "traffic over the limit",
			feature:      feature,
			featureValue: newValue(0, "b", 401),
			want:         model.Error{Code: constant.TrafficOverflow, Reason: "total traffic=600 exceeds limit=1000"},
		},
		{
			name:         "whitelist conflict",
			feature:      feature,
			featureValue: newValue(0, "b", 400, "alice"),
			want:         model.Error{Code: constant.Error, Reason: "whitelist=alice conflicts,need remove"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkError(t, ValidateFeatureValueCreate(tt.feature, tt.featureValue), tt.want)
		})
	}
}
