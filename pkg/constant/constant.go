package constant

const DB_CONNECT_TEMPLATE string = "%s:%s@tcp(%s)/%s?charset=utf8mb4&parseTime=True&loc=Local"

type Code uint32

const TotalTraffic uint32 = 1000

const (
	OK                      Code = 0
	Error                   Code = 1
	FeatureValueNotExist    Code = 2
	TrafficOverflow         Code = 3
	LackDefaultFeatureValue Code = 4
	FeatureNameEmpty        Code = 5
	FeatureKeyEmpty         Code = 6
	FeatureValueNotFound    Code = 7
	FeatureNotFound         Code = 8
	InternalError           Code = 9
)

// Sizes of the database columns, in characters. Lists are stored as JSON.
const (
	MaxTextLength      = 255
	MaxBlacklistLength = 2000
	MaxWhitelistLength = 20000
)

const (
	ReasonTypeBlacklist uint8 = 1
	ReasonTypeWhitelist uint8 = 2
	ReasonTypeHash      uint8 = 3
)
