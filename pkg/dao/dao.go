package dao

import (
	"context"
	"fmt"

	"github.com/qingyangcx/feature-flag/pkg/config"
	"github.com/qingyangcx/feature-flag/pkg/constant"
	"github.com/qingyangcx/feature-flag/pkg/logger"
	"github.com/qingyangcx/feature-flag/pkg/model"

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

func (dao *Dao) CreateFeature(ctx context.Context, feature *model.Feature) error {
	return dao.db.Create(feature).Error
}

func (dao *Dao) ModifyFeature(ctx context.Context, id uint64, conditions map[string]interface{}) error {
	return dao.db.Model(&model.Feature{ID: id}).Updates(conditions).Error
}

// ModifyFeatureValue updates one value. If that makes it the default value, the
// previous default is cleared in the same transaction.
func (dao *Dao) ModifyFeatureValue(ctx context.Context, featureValue *model.FeatureValue, conditions map[string]interface{}) error {
	return dao.db.Transaction(func(tx *gorm.DB) error {
		if conditions["default"] == true {
			// Lock the feature, so that requests that change its default run one after the other.
			feature := &model.Feature{}
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").First(feature, *featureValue.FeatureID).Error; err != nil {
				return err
			}
			err := tx.Model(&model.FeatureValue{}).
				Where(map[string]interface{}{"feature_id": *featureValue.FeatureID, "default": true}).
				Where("id <> ?", featureValue.ID).
				Update("default", false).Error
			if err != nil {
				return err
			}
		}
		return tx.Model(featureValue).
			Where(map[string]interface{}{"id": featureValue.ID, "feature_id": featureValue.FeatureID}).
			Updates(conditions).Error
	})
}

func (dao *Dao) GetFeature(feature *model.Feature) error {
	return dao.db.Preload("FeatureValues").First(feature).Error
}

func (dao *Dao) GetFeatureList1(conditions map[string]interface{}) (features []*model.Feature, err error) {
	features = make([]*model.Feature, 0)
	err = dao.db.Preload("FeatureValues").Where(conditions).Find(&features).Error
	return
}

func (dao *Dao) GetFeatureList2(conditions [][2]interface{}) (features []*model.Feature, err error) {
	features = make([]*model.Feature, 0)
	tx := dao.db
	for _, condition := range conditions {
		if len(condition) != 2 {
			logger.Logger.Warnf("invalid condition: %v", condition)
			continue
		}
		tx = tx.Where(condition[0], condition[1])
	}
	err = tx.Preload("FeatureValues").Find(&features).Error
	return
}

func (dao *Dao) CreateFeatureValue(ctx context.Context, featureValue *model.FeatureValue) error {
	return dao.db.Create(featureValue).Error
}
