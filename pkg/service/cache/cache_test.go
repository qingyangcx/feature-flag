package cache

import (
	"errors"
	"reflect"
	"testing"

	"github.com/iterate-daily/feature-flag/pkg/model"
)

type fakeStore struct {
	features []*model.Feature
	err      error
}

func (s fakeStore) GetFeatureList1(conditions map[string]interface{}) ([]*model.Feature, error) {
	if !reflect.DeepEqual(conditions, map[string]interface{}{"valid": true}) {
		return nil, errors.New("the cache must only load valid features")
	}
	return s.features, s.err
}

func TestNewCacheLoadsBeforeReturning(t *testing.T) {
	c, err := NewCache(fakeStore{features: []*model.Feature{{ID: 1, Namespace: "web"}}})
	if err != nil {
		t.Fatal(err)
	}
	if c.Get()["web"][1] == nil {
		t.Error("feature is not cached")
	}
}

func TestNewCacheFailsWhenFirstLoadFails(t *testing.T) {
	want := errors.New("no database")
	c, err := NewCache(fakeStore{err: want})
	if c != nil || !errors.Is(err, want) {
		t.Errorf("NewCache() = %v, %v, want nil, %v", c, err, want)
	}
}

func TestLoadKeepsFeaturesOnError(t *testing.T) {
	c := &Cache{store: fakeStore{err: errors.New("no database")}}
	c.UpdateFromFeatures([]*model.Feature{{ID: 1, Namespace: "web"}})
	if err := c.Load(); err == nil {
		t.Error("Load() = nil, want an error")
	}
	if c.Get()["web"][1] == nil {
		t.Error("cached feature is lost after a failed load")
	}
}

func TestUpdateFromFeaturesGroupsByNamespace(t *testing.T) {
	tests := []struct {
		name     string
		features []*model.Feature
		want     map[string][]uint64
	}{
		{"no features", nil, map[string][]uint64{}},
		{
			"two namespaces",
			[]*model.Feature{
				{ID: 1, Namespace: "web", Key: "a"},
				{ID: 2, Namespace: "web", Key: "b"},
				{ID: 3, Namespace: "app", Key: "a"},
			},
			map[string][]uint64{"web": {1, 2}, "app": {3}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Cache{}
			c.UpdateFromFeatures(tt.features)
			got := c.Get()
			if len(got) != len(tt.want) {
				t.Fatalf("got %d namespaces, want %d", len(got), len(tt.want))
			}
			for namespace, ids := range tt.want {
				if len(got[namespace]) != len(ids) {
					t.Errorf("namespace %s: got %d features, want %d", namespace, len(got[namespace]), len(ids))
				}
				for _, id := range ids {
					if feature := got[namespace][id]; feature == nil || feature.ID != id {
						t.Errorf("namespace %s: feature %d missing", namespace, id)
					}
				}
			}
		})
	}
}

func TestUpdateFromFeaturesFillsDerivedFields(t *testing.T) {
	isDefault, notDefault := true, false
	off := &model.FeatureValue{ID: 10, Value: "off", Default: &isDefault}
	on := &model.FeatureValue{ID: 11, Value: "on", Default: &notDefault, Whitelist: []string{"alice", "bob"}}
	unset := &model.FeatureValue{ID: 12, Value: "unset"}
	feature := &model.Feature{
		ID: 1, Namespace: "web", Key: "a", Blacklist: []string{"mallory"},
		FeatureValues: []*model.FeatureValue{on, off, unset},
	}
	(&Cache{}).UpdateFromFeatures([]*model.Feature{feature})

	if feature.DefaultValue != off {
		t.Errorf("DefaultValue = %+v, want %+v", feature.DefaultValue, off)
	}
	if want := map[string]struct{}{"mallory": {}}; !reflect.DeepEqual(feature.BlacklistSet, want) {
		t.Errorf("BlacklistSet = %v, want %v", feature.BlacklistSet, want)
	}
	if want := map[string]struct{}{"alice": {}, "bob": {}}; !reflect.DeepEqual(on.WhitelistSet, want) {
		t.Errorf("WhitelistSet = %v, want %v", on.WhitelistSet, want)
	}
	if len(off.WhitelistSet) != 0 {
		t.Errorf("WhitelistSet = %v, want empty", off.WhitelistSet)
	}
}

func TestUpdateFromFeaturesSeedDependsOnKey(t *testing.T) {
	first := &model.Feature{ID: 1, Key: "a"}
	sameKey := &model.Feature{ID: 2, Key: "a"}
	otherKey := &model.Feature{ID: 3, Key: "b"}
	(&Cache{}).UpdateFromFeatures([]*model.Feature{first, sameKey, otherKey})

	if first.Seed != sameKey.Seed {
		t.Errorf("same key gave seeds %d and %d", first.Seed, sameKey.Seed)
	}
	if first.Seed == otherKey.Seed {
		t.Errorf("different keys gave the same seed %d", first.Seed)
	}
}

func TestUpdateReplacesPreviousFeatures(t *testing.T) {
	c := &Cache{}
	c.UpdateFromFeatures([]*model.Feature{{ID: 1, Namespace: "old"}})
	c.UpdateFromFeatures([]*model.Feature{{ID: 2, Namespace: "new"}})
	got := c.Get()
	if _, ok := got["old"]; ok {
		t.Error("removed feature is still cached")
	}
	if got["new"][2] == nil {
		t.Error("new feature is not cached")
	}
}
