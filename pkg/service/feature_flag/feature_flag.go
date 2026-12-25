package feature_flag

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/iterate-daily/feature-flag/pkg/constant"
	"github.com/iterate-daily/feature-flag/pkg/logger"
	"github.com/iterate-daily/feature-flag/pkg/model"

	"gorm.io/gorm"
)

// Store is the part of the dao that the service needs.
type Store interface {
	Transaction(ctx context.Context, fn func(ctx context.Context) error) error
	LockFeature(ctx context.Context, id uint64) (*model.Feature, error)
	CreateFeature(ctx context.Context, feature *model.Feature) error
	ModifyFeature(ctx context.Context, id uint64, conditions map[string]interface{}) error
	GetFeature(ctx context.Context, id uint64) (*model.Feature, error)
	GetFeatureList2(ctx context.Context, conditions [][2]interface{}) ([]*model.Feature, error)
	CreateFeatureValue(ctx context.Context, featureValue *model.FeatureValue) error
	ModifyFeatureValue(ctx context.Context, id uint64, conditions map[string]interface{}) error
}

type FeatureService struct {
	dao Store
}

func NewFeatureService(store Store) *FeatureService {
	return &FeatureService{dao: store}
}

// requestError is an error that the caller of the API should see.
type requestError model.Error

func (e requestError) Error() string {
	return e.Reason
}

// check turns the result of a validation into an error.
func check(errModel model.Error) error {
	if errModel.Code == constant.OK {
		return nil
	}
	return requestError(errModel)
}

func featureNotFound(id uint64) error {
	return requestError{Code: constant.FeatureNotFound, Reason: fmt.Sprintf("not found feature for id=%d", id)}
}

// toModelError logs unexpected errors and hides their details from the caller.
func toModelError(action string, err error) model.Error {
	if err == nil {
		return model.Error{Code: constant.OK}
	}
	var reqErr requestError
	if errors.As(err, &reqErr) {
		return model.Error(reqErr)
	}
	logger.Logger.Errorf("%s failed: %v", action, err)
	return model.Error{Code: constant.InternalError, Reason: "internal error"}
}

// changeFeature runs change in a transaction that holds a lock on the feature,
// so the feature can not change between the checks and the update.
func (s *FeatureService) changeFeature(ctx context.Context, id uint64, change func(ctx context.Context, current *model.Feature) error) error {
	return s.dao.Transaction(ctx, func(ctx context.Context) error {
		current, err := s.dao.LockFeature(ctx, id)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return featureNotFound(id)
		}
		if err != nil {
			return err
		}
		return change(ctx, current)
	})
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
	// The database sets IDs and times. An ID from the caller could take over a
	// value of another feature.
	feature.ID = 0
	feature.CreateTime, feature.ModifyTime = time.Time{}, time.Time{}
	for _, value := range feature.FeatureValues {
		value.FeatureID = nil
		resetGenerated(value)
	}
	if err := s.dao.CreateFeature(ctx, feature); err != nil {
		return nil, toModelError("create feature", err)
	}
	return &feature.ID, model.Error{Code: constant.OK}
}

func resetGenerated(featureValue *model.FeatureValue) {
	featureValue.ID = 0
	featureValue.CreateTime, featureValue.ModifyTime = time.Time{}, time.Time{}
}

// ModifyFeatureFlag changes the name, valid flag and blacklist. Fields that are
// not set stay as they are. The key and namespace are fixed: a new key would
// assign users to other values, a new namespace would break existing callers.
func (s *FeatureService) ModifyFeatureFlag(ctx context.Context, feature *model.Feature) model.Error {
	return toModelError("modify feature", s.changeFeature(ctx, feature.ID, func(ctx context.Context, current *model.Feature) error {
		if feature.Key != "" && feature.Key != current.Key {
			return requestError{Code: constant.Error, Reason: "feature key can not be changed"}
		}
		if feature.Namespace != "" && feature.Namespace != current.Namespace {
			return requestError{Code: constant.Error, Reason: "feature namespace can not be changed"}
		}
		conditions := make(map[string]interface{})
		if feature.Name != "" {
			if err := check(validateText("feature name", feature.Name)); err != nil {
				return err
			}
			conditions["name"] = feature.Name
		}
		if feature.Valid != nil {
			conditions["valid"] = *feature.Valid
		}
		if feature.Blacklist != nil {
			if err := check(ValidateBlacklist(feature.Blacklist, current)); err != nil {
				return err
			}
			blacklist, err := json.Marshal(feature.Blacklist)
			if err != nil {
				return err
			}
			conditions["blacklist"] = blacklist
		}
		if len(conditions) == 0 {
			return nil
		}
		return s.dao.ModifyFeature(ctx, current.ID, conditions)
	}))
}

func (s *FeatureService) ModifyFeatureValue(ctx context.Context, featureValue *model.FeatureValue) model.Error {
	return toModelError("modify feature value", s.changeFeature(ctx, *featureValue.FeatureID, func(ctx context.Context, feature *model.Feature) error {
		index := slices.IndexFunc(feature.FeatureValues, func(value *model.FeatureValue) bool { return value.ID == featureValue.ID })
		if index < 0 {
			return requestError{Code: constant.FeatureValueNotFound, Reason: fmt.Sprintf("not found feature value id=%d in feature id=%d", featureValue.ID, feature.ID)}
		}
		current := feature.FeatureValues[index]
		conditions := make(map[string]interface{})
		if featureValue.Default != nil {
			if *featureValue.Default {
				conditions["default"] = true
			} else if current.Default != nil && *current.Default {
				return requestError{Code: constant.LackDefaultFeatureValue, Reason: "a feature needs one default value, set default=true on another value instead"}
			}
		}
		if featureValue.Traffic != nil {
			if err := check(ValidateTraffic(featureValue, feature)); err != nil {
				return err
			}
			conditions["traffic"] = *featureValue.Traffic
		}
		if featureValue.Value != "" {
			if err := check(ValidateValue(featureValue, feature)); err != nil {
				return err
			}
			conditions["feature_value"] = featureValue.Value
		}
		if featureValue.Whitelist != nil {
			if err := check(ValidateWhitelist(featureValue, feature)); err != nil {
				return err
			}
			whitelist, err := json.Marshal(featureValue.Whitelist)
			if err != nil {
				return err
			}
			conditions["whitelist"] = whitelist
		}
		if len(conditions) == 0 {
			return nil
		}
		if conditions["default"] == true {
			for _, value := range otherValues(featureValue, feature) {
				if value.Default == nil || !*value.Default {
					continue
				}
				if err := s.dao.ModifyFeatureValue(ctx, value.ID, map[string]interface{}{"default": false}); err != nil {
					return err
				}
			}
		}
		return s.dao.ModifyFeatureValue(ctx, current.ID, conditions)
	}))
}

func (s *FeatureService) GetFeature(ctx context.Context, id uint64) (*model.Feature, model.Error) {
	feature, err := s.dao.GetFeature(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = featureNotFound(id)
	}
	if err != nil {
		return nil, toModelError("get feature", err)
	}
	return feature, model.Error{Code: constant.OK}
}

// likeEscaper makes % and _ match only themselves in a "like ? escape '!'" condition.
var likeEscaper = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func (s *FeatureService) GetFeatureList(ctx context.Context, req *model.GetFeatureListReq) ([]*model.Feature, model.Error) {
	for _, filter := range []string{req.Name, req.Key, req.Namespace} {
		if !storable(filter) {
			// No stored text can match, and MySQL returns an error for it.
			return []*model.Feature{}, model.Error{Code: constant.OK}
		}
	}
	conditions := make([][2]interface{}, 0)
	if len(req.IDs) > 0 {
		conditions = append(conditions, [2]interface{}{"id in ?", req.IDs})
	}
	if req.Key != "" {
		conditions = append(conditions, [2]interface{}{"feature_key like ? escape '!'", "%" + likeEscaper.Replace(req.Key) + "%"})
	}
	if req.Name != "" {
		conditions = append(conditions, [2]interface{}{"name like ? escape '!'", "%" + likeEscaper.Replace(req.Name) + "%"})
	}
	if req.Namespace != "" {
		conditions = append(conditions, [2]interface{}{"namespace = ?", req.Namespace})
	}
	if req.Valid != nil {
		conditions = append(conditions, [2]interface{}{"valid = ?", *req.Valid})
	}
	features, err := s.dao.GetFeatureList2(ctx, conditions)
	if err != nil {
		return nil, toModelError("get feature list", err)
	}
	if req.Namespace != "" {
		// MySQL ignores case and trailing spaces here, splits do not.
		features = slices.DeleteFunc(features, func(feature *model.Feature) bool { return feature.Namespace != req.Namespace })
	}
	return features, model.Error{Code: constant.OK}
}

func (s *FeatureService) CreateFeatureValue(ctx context.Context, featureValue *model.FeatureValue) (*uint64, model.Error) {
	if featureValue == nil || featureValue.FeatureID == nil {
		return nil, model.Error{Code: constant.Error, Reason: "lack of feature_id"}
	}
	resetGenerated(featureValue)
	err := s.changeFeature(ctx, *featureValue.FeatureID, func(ctx context.Context, feature *model.Feature) error {
		if err := check(ValidateFeatureValueCreate(feature, featureValue)); err != nil {
			return err
		}
		return s.dao.CreateFeatureValue(ctx, featureValue)
	})
	if err != nil {
		return nil, toModelError("create feature value", err)
	}
	return &featureValue.ID, model.Error{Code: constant.OK}
}
