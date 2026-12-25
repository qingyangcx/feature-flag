package dao

import (
	"context"
	"fmt"

	"github.com/iterate-daily/feature-flag/pkg/config"
	"github.com/iterate-daily/feature-flag/pkg/constant"
	"github.com/iterate-daily/feature-flag/pkg/logger"
	"github.com/iterate-daily/feature-flag/pkg/model"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Dao struct {
	db *gorm.DB
}

func NewDao() *Dao {
	database := config.GlobalConfig.Database
	dsn := fmt.Sprintf(constant.DB_CONNECT_TEMPLATE, database.User, database.Password, database.Url, database.Db)
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		logger.Logger.Fatalf("connect db failed,%v", err)
	}
	return &Dao{db: db}
}

type transactionKey struct{}

// Transaction runs fn in a database transaction. Calls that use the context
// passed to fn are part of it. An error from fn rolls everything back.
func (dao *Dao) Transaction(ctx context.Context, fn func(ctx context.Context) error) error {
	return dao.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(context.WithValue(ctx, transactionKey{}, tx))
	})
}

func (dao *Dao) conn(ctx context.Context) *gorm.DB {
	if tx, ok := ctx.Value(transactionKey{}).(*gorm.DB); ok {
		return tx
	}
	return dao.db.WithContext(ctx)
}

// preloadValues loads the values in a fixed order. The order decides which hash
// buckets belong to which value, so it must not depend on the query plan.
func preloadValues(db *gorm.DB) *gorm.DB {
	return db.Preload("FeatureValues", func(db *gorm.DB) *gorm.DB { return db.Order("id") })
}

func (dao *Dao) CreateFeature(ctx context.Context, feature *model.Feature) error {
	return dao.conn(ctx).Create(feature).Error
}

func (dao *Dao) ModifyFeature(ctx context.Context, id uint64, conditions map[string]interface{}) error {
	return dao.conn(ctx).Model(&model.Feature{}).Where("id = ?", id).Updates(conditions).Error
}

func (dao *Dao) ModifyFeatureValue(ctx context.Context, id uint64, conditions map[string]interface{}) error {
	return dao.conn(ctx).Model(&model.FeatureValue{}).Where("id = ?", id).Updates(conditions).Error
}

func (dao *Dao) GetFeature(ctx context.Context, id uint64) (*model.Feature, error) {
	feature := &model.Feature{}
	// An explicit condition, because gorm ignores a primary key of 0 and would return the first feature.
	if err := preloadValues(dao.conn(ctx)).Where("id = ?", id).First(feature).Error; err != nil {
		return nil, err
	}
	return feature, nil
}

// LockFeature is GetFeature for use in a Transaction. Other transactions that
// lock the same feature wait until this one ends.
func (dao *Dao) LockFeature(ctx context.Context, id uint64) (*model.Feature, error) {
	err := dao.conn(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", id).First(&model.Feature{}).Error
	if err != nil {
		return nil, err
	}
	return dao.GetFeature(ctx, id)
}

func (dao *Dao) GetFeatureList1(conditions map[string]interface{}) (features []*model.Feature, err error) {
	features = make([]*model.Feature, 0)
	err = preloadValues(dao.db).Where(conditions).Order("id").Find(&features).Error
	return
}

func (dao *Dao) GetFeatureList2(ctx context.Context, conditions [][2]interface{}) (features []*model.Feature, err error) {
	features = make([]*model.Feature, 0)
	tx := dao.conn(ctx)
	for _, condition := range conditions {
		tx = tx.Where(condition[0], condition[1])
	}
	err = preloadValues(tx).Order("id").Find(&features).Error
	return
}

func (dao *Dao) CreateFeatureValue(ctx context.Context, featureValue *model.FeatureValue) error {
	return dao.conn(ctx).Create(featureValue).Error
}
