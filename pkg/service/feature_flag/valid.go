package feature_flag

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/iterate-daily/feature-flag/pkg/constant"
	"github.com/iterate-daily/feature-flag/pkg/model"
)

func ValidateFeatureCreate(feature *model.Feature) model.Error {
	if feature.Name == "" {
		return model.Error{Code: constant.FeatureNameEmpty, Reason: "feature name empty"}
	}
	if feature.Key == "" {
		return model.Error{Code: constant.FeatureKeyEmpty, Reason: "feature key empty"}
	}
	if feature.Namespace == "" {
		return model.Error{Code: constant.Error, Reason: "feature namespace empty"}
	}
	for _, text := range [][2]string{{"feature name", feature.Name}, {"feature key", feature.Key}, {"feature namespace", feature.Namespace}} {
		if errModel := validateText(text[0], text[1]); errModel.Code != constant.OK {
			return errModel
		}
	}
	if errModel := validateList("blacklist", feature.Blacklist, constant.MaxBlacklistLength); errModel.Code != constant.OK {
		return errModel
	}
	if len(feature.FeatureValues) == 0 {
		return model.Error{Code: constant.FeatureValueNotExist, Reason: "feature values not exist"}
	}

	defaultCount := 0
	seen := make(map[string]struct{})
	for _, value := range feature.FeatureValues {
		if value == nil {
			return model.Error{Code: constant.Error, Reason: "feature value is null"}
		}
		if errModel := validateValueTraffic(value); errModel.Code != constant.OK {
			return errModel
		}
		if errModel := validateValueText(value); errModel.Code != constant.OK {
			return errModel
		}
		if _, ok := seen[value.Value]; ok {
			return duplicateValueError(value.Value)
		}
		seen[value.Value] = struct{}{}
		fillDefault(value)
		if *value.Default {
			defaultCount++
		}
	}
	if defaultCount == 0 {
		return model.Error{Code: constant.LackDefaultFeatureValue, Reason: "need mark one feature value default"}
	}
	if defaultCount > 1 {
		return model.Error{Code: constant.Error, Reason: fmt.Sprintf("only one feature value can be default, got %d", defaultCount)}
	}
	if errModel := validateTrafficSum(feature.FeatureValues); errModel.Code != constant.OK {
		return errModel
	}
	for i, value := range feature.FeatureValues {
		if errModel := validateWhitelistConflict(value.Whitelist, feature.Blacklist, feature.FeatureValues[:i]); errModel.Code != constant.OK {
			return errModel
		}
	}
	return model.Error{Code: constant.OK}
}

// ValidateTraffic checks the new traffic of an existing value against the other values.
func ValidateTraffic(featureValue *model.FeatureValue, feature *model.Feature) model.Error {
	if featureValue == nil || feature == nil {
		return model.Error{Code: constant.Error, Reason: "invalid feature"}
	}
	if errModel := validateValueTraffic(featureValue); errModel.Code != constant.OK {
		return errModel
	}
	return validateTrafficSum(append(otherValues(featureValue, feature), featureValue))
}

// ValidateValue checks that no other value of the feature has the same content.
func ValidateValue(featureValue *model.FeatureValue, feature *model.Feature) model.Error {
	if featureValue == nil || feature == nil {
		return model.Error{Code: constant.Error, Reason: "invalid feature"}
	}
	if errModel := validateText("feature value", featureValue.Value); errModel.Code != constant.OK {
		return errModel
	}
	for _, value := range otherValues(featureValue, feature) {
		if value.Value == featureValue.Value {
			return duplicateValueError(value.Value)
		}
	}
	return model.Error{Code: constant.OK}
}

// ValidateWhitelist checks the whitelist of a value against the blacklist and the other whitelists.
func ValidateWhitelist(featureValue *model.FeatureValue, feature *model.Feature) model.Error {
	if featureValue == nil || feature == nil {
		return model.Error{Code: constant.Error, Reason: "invalid feature"}
	}
	if errModel := validateList("whitelist", featureValue.Whitelist, constant.MaxWhitelistLength); errModel.Code != constant.OK {
		return errModel
	}
	return validateWhitelistConflict(featureValue.Whitelist, feature.Blacklist, otherValues(featureValue, feature))
}

// ValidateBlacklist checks a new blacklist against the whitelists of the feature.
func ValidateBlacklist(blacklist []string, feature *model.Feature) model.Error {
	if feature == nil {
		return model.Error{Code: constant.Error, Reason: "invalid feature"}
	}
	if errModel := validateList("blacklist", blacklist, constant.MaxBlacklistLength); errModel.Code != constant.OK {
		return errModel
	}
	for _, value := range feature.FeatureValues {
		if errModel := validateWhitelistConflict(value.Whitelist, blacklist, nil); errModel.Code != constant.OK {
			return errModel
		}
	}
	return model.Error{Code: constant.OK}
}

func ValidateFeatureValueCreate(feature *model.Feature, featureValue *model.FeatureValue) model.Error {
	if feature == nil || featureValue == nil {
		return model.Error{Code: constant.Error, Reason: "feature or feature value invalid"}
	}
	if errModel := validateValueTraffic(featureValue); errModel.Code != constant.OK {
		return errModel
	}
	if errModel := validateValueText(featureValue); errModel.Code != constant.OK {
		return errModel
	}
	fillDefault(featureValue)
	if *featureValue.Default {
		return model.Error{Code: constant.Error, Reason: "can not create default value"}
	}
	for _, value := range feature.FeatureValues {
		if value.Value == featureValue.Value {
			return duplicateValueError(value.Value)
		}
	}
	values := append([]*model.FeatureValue{featureValue}, feature.FeatureValues...)
	if errModel := validateTrafficSum(values); errModel.Code != constant.OK {
		return errModel
	}
	return validateWhitelistConflict(featureValue.Whitelist, feature.Blacklist, feature.FeatureValues)
}

// storable reports whether the utf8mb3 columns can hold the text. They have no
// room for characters that need four bytes, such as most emoji.
func storable(text string) bool {
	return !strings.ContainsFunc(text, func(r rune) bool { return r > 0xFFFF })
}

func validateText(name, text string) model.Error {
	if !storable(text) {
		return model.Error{Code: constant.Error, Reason: name + " has a character that is not supported, for example an emoji"}
	}
	if length := utf8.RuneCountInString(text); length > constant.MaxTextLength {
		return model.Error{Code: constant.Error, Reason: fmt.Sprintf("%s has %d characters, limit=%d", name, length, constant.MaxTextLength)}
	}
	return model.Error{Code: constant.OK}
}

func validateList(name string, list []string, limit int) model.Error {
	data, err := json.Marshal(list)
	if err != nil {
		return model.Error{Code: constant.Error, Reason: err.Error()}
	}
	if !storable(string(data)) {
		return model.Error{Code: constant.Error, Reason: name + " has a character that is not supported, for example an emoji"}
	}
	if length := utf8.RuneCount(data); length > limit {
		return model.Error{Code: constant.Error, Reason: fmt.Sprintf("%s has %d characters as JSON, limit=%d", name, length, limit)}
	}
	return model.Error{Code: constant.OK}
}

func validateValueText(featureValue *model.FeatureValue) model.Error {
	if errModel := validateText("feature value", featureValue.Value); errModel.Code != constant.OK {
		return errModel
	}
	return validateList("whitelist", featureValue.Whitelist, constant.MaxWhitelistLength)
}

func fillDefault(featureValue *model.FeatureValue) {
	if featureValue.Default == nil {
		featureValue.Default = new(bool)
	}
}

func duplicateValueError(value string) model.Error {
	return model.Error{Code: constant.Error, Reason: fmt.Sprintf("feature value=%s already exists", value)}
}

func otherValues(featureValue *model.FeatureValue, feature *model.Feature) []*model.FeatureValue {
	others := make([]*model.FeatureValue, 0, len(feature.FeatureValues))
	for _, value := range feature.FeatureValues {
		if value.ID != featureValue.ID {
			others = append(others, value)
		}
	}
	return others
}

func validateValueTraffic(featureValue *model.FeatureValue) model.Error {
	if featureValue.Traffic == nil {
		return model.Error{Code: constant.Error, Reason: fmt.Sprintf("traffic missing for feature value=%s", featureValue.Value)}
	}
	if *featureValue.Traffic > constant.TotalTraffic {
		return model.Error{Code: constant.TrafficOverflow, Reason: fmt.Sprintf("traffic=%d exceeds limit=%d", *featureValue.Traffic, constant.TotalTraffic)}
	}
	return model.Error{Code: constant.OK}
}

// validateTrafficSum adds in uint64 so that the sum can not wrap around.
func validateTrafficSum(values []*model.FeatureValue) model.Error {
	var sum uint64
	for _, value := range values {
		if value.Traffic != nil {
			sum += uint64(*value.Traffic)
		}
	}
	if sum > uint64(constant.TotalTraffic) {
		return model.Error{Code: constant.TrafficOverflow, Reason: fmt.Sprintf("total traffic=%d exceeds limit=%d", sum, constant.TotalTraffic)}
	}
	return model.Error{Code: constant.OK}
}

func validateWhitelistConflict(whitelist, blacklist []string, others []*model.FeatureValue) model.Error {
	identities := make(map[string]struct{}, len(whitelist))
	for _, identity := range whitelist {
		identities[identity] = struct{}{}
	}
	for _, identity := range blacklist {
		if _, ok := identities[identity]; ok {
			return model.Error{Code: constant.Error, Reason: fmt.Sprintf("identity=%s is in both the blacklist and a whitelist", identity)}
		}
	}
	for _, value := range others {
		for _, identity := range value.Whitelist {
			if _, ok := identities[identity]; ok {
				return model.Error{Code: constant.Error, Reason: fmt.Sprintf("identity=%s is in more than one whitelist", identity)}
			}
		}
	}
	return model.Error{Code: constant.OK}
}
