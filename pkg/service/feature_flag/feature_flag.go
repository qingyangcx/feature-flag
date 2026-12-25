package feature_flag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/qingyangcx/feature-flag/pkg/constant"
	"github.com/qingyangcx/feature-flag/pkg/logger"
	"github.com/qingyangcx/feature-flag/pkg/model"

	"gorm.io/gorm"
)

// Store is the part of the dao that the service needs.
type Store interface {
	CreateFeature(ctx context.Context, feature *model.Feature) error
	ModifyFeature(ctx context.Context, id uint64, conditions map[string]interface{}) error
	GetFeature(feature *model.Feature) error
	GetFeatureList2(conditions [][2]interface{}) ([]*model.Feature, error)
	CreateFeatureValue(ctx context.Context, featureValue *model.FeatureValue) error
	ModifyFeatureValue(ctx context.Context, featureValue *model.FeatureValue, conditions map[string]interface{}) error
}

type FeatureService struct {
	dao Store
}

func NewFeatureService(store Store) *FeatureService {
	return &FeatureService{dao: store}
}

func (s *FeatureService) CreateFeatureFlag(ctx context.Context, feature *model.Feature) (*uint64, model.Error) {
	errModel := ValidateFeatureCreate(feature)
	if errModel.Code != constant.OK {
		return nil, errModel
	}
	if feature.Valid == nil {
		// Same as the default of the database column.
		valid := true
		feature.Valid = &valid
	}
	err := s.dao.CreateFeature(ctx, feature)
	if err != nil {
		return nil, model.Error{Code: constant.Error, Reason: err.Error()}
	}
	return &feature.ID, model.Error{Code: constant.OK}
}

// ModifyFeatureFlag changes the name, valid flag and blacklist. Fields that are
// not set stay as they are. The key and namespace are fixed: a new key would
// assign users to other values, a new namespace would break existing callers.
func (s *FeatureService) ModifyFeatureFlag(ctx context.Context, feature *model.Feature) model.Error {
	current := &model.Feature{}
	current.ID = feature.ID
	if err := s.dao.GetFeature(current); err != nil {
		return model.Error{Code: constant.Error, Reason: err.Error()}
	}
	if feature.Key != "" && feature.Key != current.Key {
		return model.Error{Code: constant.Error, Reason: "feature key can not be changed"}
	}
	if feature.Namespace != "" && feature.Namespace != current.Namespace {
		return model.Error{Code: constant.Error, Reason: "feature namespace can not be changed"}
	}
	conditions := make(map[string]interface{})
	if feature.Name != "" {
		conditions["name"] = feature.Name
	}
	if feature.Valid != nil {
		conditions["valid"] = *feature.Valid
	}
	if feature.Blacklist != nil {
		if errModel := ValidateBlacklist(feature.Blacklist, current); errModel.Code != constant.OK {
			return errModel
		}
		blacklist, err := json.Marshal(feature.Blacklist)
		if err != nil {
			return model.Error{Code: constant.Error, Reason: err.Error()}
		}
		conditions["blacklist"] = blacklist
	}
	if len(conditions) == 0 {
		return model.Error{Code: constant.OK}
	}
	err := s.dao.ModifyFeature(ctx, feature.ID, conditions)
	if err != nil {
		return model.Error{Code: constant.Error, Reason: err.Error()}
	}
	return model.Error{Code: constant.OK}
}

func (s *FeatureService) ModifyFeatureValue(ctx context.Context, featureValue *model.FeatureValue) model.Error {
	feature := &model.Feature{}
	feature.ID = *featureValue.FeatureID
	err := s.dao.GetFeature(feature)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return model.Error{Code: constant.Error, Reason: err.Error()}
	}
	// An unknown feature has no values, so it ends up here too.
	index := slices.IndexFunc(feature.FeatureValues, func(value *model.FeatureValue) bool { return value.ID == featureValue.ID })
	if index < 0 {
		return model.Error{Code: constant.FeatureValueNotFound, Reason: fmt.Sprintf("not found feature value id=%d in feature id=%d", featureValue.ID, *featureValue.FeatureID)}
	}
	current := feature.FeatureValues[index]
	conditions := make(map[string]interface{})
	if featureValue.Default != nil {
		if *featureValue.Default {
			conditions["default"] = true
		} else if current.Default != nil && *current.Default {
			return model.Error{Code: constant.LackDefaultFeatureValue, Reason: "a feature needs one default value, set default=true on another value instead"}
		}
	}
	if featureValue.Traffic != nil {
		errModel := ValidateTraffic(featureValue, feature)
		if errModel.Code != constant.OK {
			return errModel
		}
		conditions["traffic"] = *featureValue.Traffic
	}
	if featureValue.Value != "" {
		errModel := ValidateValue(featureValue, feature)
		if errModel.Code != constant.OK {
			return errModel
		}
		conditions["feature_value"] = featureValue.Value
	}
	if featureValue.Whitelist != nil {
		errModel := ValidateWhitelist(featureValue, feature)
		if errModel.Code != constant.OK {
			return errModel
		}
		whitelist, err := json.Marshal(featureValue.Whitelist)
		if err != nil {
			return model.Error{Code: constant.Error, Reason: err.Error()}
		}
		conditions["whitelist"] = whitelist
	}
	if len(conditions) == 0 {
		return model.Error{Code: constant.OK}
	}
	err = s.dao.ModifyFeatureValue(ctx, featureValue, conditions)
	if err != nil {
		return model.Error{Code: constant.Error, Reason: err.Error()}
	}
	return model.Error{Code: constant.OK}
}

func (s *FeatureService) GetFeature(ctx context.Context, id uint64) (*model.Feature, model.Error) {
	feature := &model.Feature{}
	feature.ID = id
	err := s.dao.GetFeature(feature)
	if err != nil {
		return nil, model.Error{Code: constant.Error, Reason: err.Error()}
	}
	return feature, model.Error{Code: constant.OK}
}

func (s *FeatureService) GetFeatureList(ctx context.Context, req *model.GetFeatureListReq) (features []*model.Feature, errorModel model.Error) {
	errorModel.Code = constant.OK
	conditions := make([][2]interface{}, 0)
	if len(req.IDs) > 0 {
		var condition [2]interface{}
		condition[0] = "id in ?"
		condition[1] = req.IDs
		conditions = append(conditions, condition)
	}
	if req.Key != "" {
		var condition [2]interface{}
		condition[0] = "feature_key like ?"
		condition[1] = fmt.Sprintf("%%%s%%", req.Key)
		conditions = append(conditions, condition)
	}
	if req.Name != "" {
		var condition [2]interface{}
		condition[0] = "name like ?"
		condition[1] = fmt.Sprintf("%%%s%%", req.Name)
		conditions = append(conditions, condition)
	}
	if req.Namespace != "" {
		var condition [2]interface{}
		condition[0] = "namespace = ?"
		condition[1] = req.Namespace
		conditions = append(conditions, condition)
	}
	if req.Valid != nil {
		var condition [2]interface{}
		condition[0] = "valid = ?"
		condition[1] = *req.Valid
		conditions = append(conditions, condition)
	}
	features, err := s.dao.GetFeatureList2(conditions)
	if err != nil {
		logger.Logger.Errorf("get feature list failed: %v", err)
		errorModel.Code = constant.Error
		errorModel.Reason = err.Error()
		return
	}
	return
}

func (s *FeatureService) CreateFeatureValue(ctx context.Context, featureValue *model.FeatureValue) (id *uint64, errorModel model.Error) {
	errorModel.Code = constant.OK
	if featureValue == nil || featureValue.FeatureID == nil {
		return nil, model.Error{Code: constant.Error, Reason: "lack of feature_id"}
	}
	feature := &model.Feature{}
	feature.ID = *featureValue.FeatureID
	err := s.dao.GetFeature(feature)
	if err != nil {
		logger.Logger.Errorf("get feature failed,err=%v", err)
		errorModel.Code = constant.Error
		errorModel.Reason = err.Error()
		return
	}
	errorModel = ValidateFeatureValueCreate(feature, featureValue)
	if errorModel.Code != constant.OK {
		return
	}
	err = s.dao.CreateFeatureValue(ctx, featureValue)
	if err != nil {
		logger.Logger.Errorf("create feature value=%v failed: %v", featureValue, err)
		errorModel.Code = constant.Error
		errorModel.Reason = err.Error()
		return
	}
	return &featureValue.ID, errorModel
}
