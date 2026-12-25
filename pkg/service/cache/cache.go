package cache

import (
	"sync/atomic"
	"time"

	"github.com/iterate-daily/feature-flag/pkg/hash"
	"github.com/iterate-daily/feature-flag/pkg/logger"
	"github.com/iterate-daily/feature-flag/pkg/model"
)

type Namespace2ID2Feature map[string]map[uint64]*model.Feature

// Store is the part of the dao that the cache needs.
type Store interface {
	GetFeatureList1(conditions map[string]interface{}) ([]*model.Feature, error)
}

type Cache struct {
	featureMap atomic.Pointer[Namespace2ID2Feature]
	store      Store
}

// NewCache loads the features once before it returns, so Get is safe to call
// right away. After that it refreshes them in the background.
func NewCache(store Store) (*Cache, error) {
	cache := &Cache{store: store}
	if err := cache.Load(); err != nil {
		return nil, err
	}
	go cache.memoryFlush()
	return cache, nil
}

// Load replaces the cached features with the valid features in the store.
func (c *Cache) Load() error {
	features, err := c.store.GetFeatureList1(map[string]interface{}{"valid": true})
	if err != nil {
		return err
	}
	c.UpdateFromFeatures(features)
	return nil
}

func (c *Cache) Get() Namespace2ID2Feature {
	return *c.featureMap.Load()
}

func (c *Cache) Update(featureMap Namespace2ID2Feature) {
	c.featureMap.Store(&featureMap)
}

func (c *Cache) UpdateFromFeatures(features []*model.Feature) {
	featureMap := make(Namespace2ID2Feature)
	for _, feature := range features {
		feature.Seed = hash.Sum32(feature.Key, 0)
		c.fillWhitelistAndBlacklist(feature)
		if _, ok := featureMap[feature.Namespace]; !ok {
			featureMap[feature.Namespace] = make(map[uint64]*model.Feature)
		}
		featureMap[feature.Namespace][feature.ID] = feature
	}
	c.Update(featureMap)
}

func (c *Cache) fillWhitelistAndBlacklist(feature *model.Feature) {
	feature.BlacklistSet = make(map[string]struct{})
	for _, black := range feature.Blacklist {
		feature.BlacklistSet[black] = struct{}{}
	}
	for _, featureValue := range feature.FeatureValues {
		if featureValue.Default != nil && *featureValue.Default {
			feature.DefaultValue = featureValue
		}
		featureValue.WhitelistSet = make(map[string]struct{})
		for _, white := range featureValue.Whitelist {
			featureValue.WhitelistSet[white] = struct{}{}
		}
	}
}

func (c *Cache) memoryFlush() {
	for {
		time.Sleep(time.Second)
		if err := c.Load(); err != nil {
			logger.Logger.Errorf("get feature list failed: %v", err)
		}
	}
}
