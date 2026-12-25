package feature_flag

import (
	"math"
	"strings"
	"testing"

	"github.com/iterate-daily/feature-flag/pkg/constant"
	"github.com/iterate-daily/feature-flag/pkg/model"
)

func ptr[T any](v T) *T {
	return &v
}

func newValue(id uint64, value string, traffic uint32, whitelist ...string) *model.FeatureValue {
	return &model.FeatureValue{ID: id, Value: value, Traffic: &traffic, Whitelist: whitelist}
}

func newDefaultValue(id uint64, value string, traffic uint32, whitelist ...string) *model.FeatureValue {
	featureValue := newValue(id, value, traffic, whitelist...)
	featureValue.Default = ptr(true)
	return featureValue
}

func withBlacklist(feature *model.Feature, blacklist ...string) *model.Feature {
	feature.Blacklist = blacklist
	return feature
}

func newFeature(values ...*model.FeatureValue) *model.Feature {
	return &model.Feature{Name: "demo", Key: "demo_key", Namespace: "web", FeatureValues: values}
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
			name:    "empty namespace",
			feature: &model.Feature{Name: "demo", Key: "demo_key", FeatureValues: []*model.FeatureValue{newDefaultValue(0, "a", 1000)}},
			want:    model.Error{Code: constant.Error, Reason: "feature namespace empty"},
		},
		{
			name:    "text at the length limit",
			feature: &model.Feature{Name: strings.Repeat("é", 255), Key: "k", Namespace: "web", FeatureValues: []*model.FeatureValue{newDefaultValue(0, "a", 1000, strings.Repeat("a", 19996))}},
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
		{
			name:    "one value over the limit does not wrap around",
			feature: newFeature(newDefaultValue(0, "a", math.MaxUint32), newValue(0, "b", 1)),
			want:    model.Error{Code: constant.TrafficOverflow, Reason: "traffic=4294967295 exceeds limit=1000"},
		},
		{
			name:    "missing traffic",
			feature: newFeature(newDefaultValue(0, "a", 600), &model.FeatureValue{Value: "b"}),
			want:    model.Error{Code: constant.Error, Reason: "traffic missing for feature value=b"},
		},
		{
			name:    "null value",
			feature: newFeature(newDefaultValue(0, "a", 600), nil),
			want:    model.Error{Code: constant.Error, Reason: "feature value is null"},
		},
		{
			name:    "several default values",
			feature: newFeature(newDefaultValue(0, "a", 600), newDefaultValue(0, "b", 400)),
			want:    model.Error{Code: constant.Error, Reason: "only one feature value can be default, got 2"},
		},
		{
			name:    "duplicate values",
			feature: newFeature(newDefaultValue(0, "a", 600), newValue(0, "a", 400)),
			want:    model.Error{Code: constant.Error, Reason: "feature value=a already exists"},
		},
		{
			name:    "separate whitelists and blacklist",
			feature: withBlacklist(newFeature(newDefaultValue(0, "a", 600, "alice", "alice"), newValue(0, "b", 400, "bob")), "mallory"),
		},
		{
			name:    "identity in two whitelists",
			feature: newFeature(newDefaultValue(0, "a", 600, "alice"), newValue(0, "b", 400, "bob", "alice")),
			want:    model.Error{Code: constant.Error, Reason: "identity=alice is in more than one whitelist"},
		},
		{
			name:    "identity in blacklist and whitelist",
			feature: withBlacklist(newFeature(newDefaultValue(0, "a", 600), newValue(0, "b", 400, "bob")), "bob"),
			want:    model.Error{Code: constant.Error, Reason: "identity=bob is in both the blacklist and a whitelist"},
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
		{
			// 600 + (MaxUint32 - 599) is 0 in uint32.
			name:         "over the limit does not wrap around",
			featureValue: newValue(2, "b", math.MaxUint32-599),
			feature:      feature,
			want:         model.Error{Code: constant.TrafficOverflow, Reason: "traffic=4294966696 exceeds limit=1000"},
		},
		{
			name:         "missing traffic",
			featureValue: &model.FeatureValue{ID: 2, Value: "b"},
			feature:      feature,
			want:         model.Error{Code: constant.Error, Reason: "traffic missing for feature value=b"},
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

func TestValidateValue(t *testing.T) {
	feature := newFeature(newDefaultValue(1, "a", 600), newValue(2, "b", 400))
	invalid := model.Error{Code: constant.Error, Reason: "invalid feature"}
	tests := []struct {
		name         string
		featureValue *model.FeatureValue
		feature      *model.Feature
		want         model.Error
	}{
		{name: "new content", featureValue: newValue(2, "c", 400), feature: feature},
		{name: "same content", featureValue: newValue(2, "b", 400), feature: feature},
		{
			name:         "content of another value",
			featureValue: newValue(2, "a", 400),
			feature:      feature,
			want:         model.Error{Code: constant.Error, Reason: "feature value=a already exists"},
		},
		{name: "nil feature value", feature: feature, want: invalid},
		{name: "nil feature", featureValue: newValue(2, "b", 400), want: invalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkError(t, ValidateValue(tt.featureValue, tt.feature), tt.want)
		})
	}
}

func TestValidateBlacklist(t *testing.T) {
	feature := newFeature(newDefaultValue(1, "a", 600, "alice"), newValue(2, "b", 400, "bob"))
	tests := []struct {
		name      string
		blacklist []string
		feature   *model.Feature
		want      model.Error
	}{
		{name: "no conflict", blacklist: []string{"mallory"}, feature: feature},
		{name: "empty blacklist", feature: feature},
		{
			name:      "identity in a whitelist",
			blacklist: []string{"mallory", "bob"},
			feature:   feature,
			want:      model.Error{Code: constant.Error, Reason: "identity=bob is in both the blacklist and a whitelist"},
		},
		{name: "nil feature", want: model.Error{Code: constant.Error, Reason: "invalid feature"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkError(t, ValidateBlacklist(tt.blacklist, tt.feature), tt.want)
		})
	}
}

func TestValidateWhitelist(t *testing.T) {
	feature := withBlacklist(newFeature(newValue(1, "a", 600, "alice"), newValue(2, "b", 400, "bob")), "mallory")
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
			want:         model.Error{Code: constant.Error, Reason: "identity=alice is in more than one whitelist"},
		},
		{
			name:         "identity in the blacklist",
			featureValue: newValue(2, "b", 400, "mallory"),
			feature:      feature,
			want:         model.Error{Code: constant.Error, Reason: "identity=mallory is in both the blacklist and a whitelist"},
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
	feature := withBlacklist(newFeature(newDefaultValue(1, "a", 600, "alice")), "mallory")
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
		{
			name:         "missing traffic",
			feature:      feature,
			featureValue: &model.FeatureValue{Value: "b"},
			want:         model.Error{Code: constant.Error, Reason: "traffic missing for feature value=b"},
		},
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
			name:         "traffic over the limit",
			feature:      feature,
			featureValue: newValue(0, "b", 401),
			want:         model.Error{Code: constant.TrafficOverflow, Reason: "total traffic=1001 exceeds limit=1000"},
		},
		{
			name:         "traffic over the limit does not wrap around",
			feature:      feature,
			featureValue: newValue(0, "b", math.MaxUint32-599),
			want:         model.Error{Code: constant.TrafficOverflow, Reason: "traffic=4294966696 exceeds limit=1000"},
		},
		{
			name:         "whitelist conflict",
			feature:      feature,
			featureValue: newValue(0, "b", 400, "alice"),
			want:         model.Error{Code: constant.Error, Reason: "identity=alice is in more than one whitelist"},
		},
		{
			name:         "whitelisted identity in the blacklist",
			feature:      feature,
			featureValue: newValue(0, "b", 400, "mallory"),
			want:         model.Error{Code: constant.Error, Reason: "identity=mallory is in both the blacklist and a whitelist"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checkError(t, ValidateFeatureValueCreate(tt.feature, tt.featureValue), tt.want)
		})
	}
}
