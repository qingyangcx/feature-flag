package handler

import (
	"fmt"
	"strings"

	"github.com/iterate-daily/feature-flag/pkg/model"
)

// The functions here describe a request for the log. They leave out the
// identities in blacklists and whitelists, because those can be personal data.

func describeFeature(feature *model.Feature) string {
	values := make([]string, 0, len(feature.FeatureValues))
	for _, value := range feature.FeatureValues {
		values = append(values, "{"+describeValue(value)+"}")
	}
	return fmt.Sprintf("id=%d, name=%s, key=%s, namespace=%s, valid=%s, blacklist=%s, values=[%s]",
		feature.ID, feature.Name, feature.Key, feature.Namespace, optional(feature.Valid), listSize(feature.Blacklist), strings.Join(values, ", "))
}

func describeValue(value *model.FeatureValue) string {
	if value == nil {
		return "null"
	}
	return fmt.Sprintf("id=%d, feature_id=%s, value=%s, traffic=%s, default=%s, whitelist=%s",
		value.ID, optional(value.FeatureID), value.Value, optional(value.Traffic), optional(value.Default), listSize(value.Whitelist))
}

func optional[T any](field *T) string {
	if field == nil {
		return "unset"
	}
	return fmt.Sprint(*field)
}

func listSize(list []string) string {
	if list == nil {
		return "unset"
	}
	return fmt.Sprintf("%d identities", len(list))
}
