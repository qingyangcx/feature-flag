package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/qingyangcx/feature-flag/pkg/constant"
	"github.com/qingyangcx/feature-flag/pkg/logger"
	"github.com/qingyangcx/feature-flag/pkg/model"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	logger.Logger = logrus.New()
	logger.Logger.SetOutput(io.Discard)
	os.Exit(m.Run())
}

// fakeStore keeps features in memory. It returns copies, like a database.
type fakeStore struct {
	mu       sync.Mutex
	features []*model.Feature
	nextID   uint64
	err      error
}

func clone(feature *model.Feature) *model.Feature {
	data, err := json.Marshal(feature)
	if err != nil {
		panic(err)
	}
	result := &model.Feature{}
	if err := json.Unmarshal(data, result); err != nil {
		panic(err)
	}
	return result
}

func (s *fakeStore) newID() uint64 {
	s.nextID++
	return s.nextID
}

func (s *fakeStore) find(id uint64) *model.Feature {
	for _, feature := range s.features {
		if feature.ID == id {
			return feature
		}
	}
	return nil
}

func (s *fakeStore) filter(match func(*model.Feature) bool) ([]*model.Feature, error) {
	result := []*model.Feature{}
	for _, feature := range s.features {
		if match(feature) {
			result = append(result, clone(feature))
		}
	}
	return result, s.err
}

func (s *fakeStore) CreateFeature(_ context.Context, feature *model.Feature) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if feature.Valid == nil {
		return errors.New("column 'valid' cannot be null")
	}
	feature.ID = s.newID()
	for _, value := range feature.FeatureValues {
		value.ID = s.newID()
		value.FeatureID = &feature.ID
	}
	s.features = append(s.features, clone(feature))
	return s.err
}

func (s *fakeStore) ModifyFeature(_ context.Context, id uint64, conditions map[string]interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	feature := s.find(id)
	for column, value := range conditions {
		switch column {
		case "name":
			feature.Name = value.(string)
		case "valid":
			valid := value.(bool)
			feature.Valid = &valid
		case "blacklist":
			feature.Blacklist = nil
			if err := json.Unmarshal(value.([]byte), &feature.Blacklist); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unexpected column %s", column)
		}
	}
	return s.err
}

func (s *fakeStore) GetFeature(feature *model.Feature) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	found := s.find(feature.ID)
	if found == nil {
		return gorm.ErrRecordNotFound
	}
	*feature = *clone(found)
	return s.err
}

func (s *fakeStore) GetFeatureList1(map[string]interface{}) ([]*model.Feature, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.filter(func(feature *model.Feature) bool { return *feature.Valid })
}

func (s *fakeStore) GetFeatureList2(conditions [][2]interface{}) ([]*model.Feature, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.filter(func(feature *model.Feature) bool {
		for _, condition := range conditions {
			ok := false
			switch condition[0] {
			case "id in ?":
				ok = slices.Contains(condition[1].([]uint64), feature.ID)
			case "name like ?":
				ok = strings.Contains(feature.Name, strings.Trim(condition[1].(string), "%"))
			case "feature_key like ?":
				ok = strings.Contains(feature.Key, strings.Trim(condition[1].(string), "%"))
			case "namespace = ?":
				ok = feature.Namespace == condition[1]
			case "valid = ?":
				ok = *feature.Valid == condition[1]
			}
			if !ok {
				return false
			}
		}
		return true
	})
}

func (s *fakeStore) CreateFeatureValue(_ context.Context, featureValue *model.FeatureValue) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if featureValue.Default == nil {
		return errors.New("column 'default' cannot be null")
	}
	featureValue.ID = s.newID()
	value := *featureValue
	feature := s.find(*featureValue.FeatureID)
	feature.FeatureValues = append(feature.FeatureValues, &value)
	return s.err
}

func (s *fakeStore) ModifyFeatureValue(_ context.Context, featureValue *model.FeatureValue, conditions map[string]interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, value := range s.find(*featureValue.FeatureID).FeatureValues {
		if conditions["default"] == true {
			isDefault := value.ID == featureValue.ID
			value.Default = &isDefault
		}
		if value.ID != featureValue.ID {
			continue
		}
		if traffic, ok := conditions["traffic"]; ok {
			traffic := traffic.(uint32)
			value.Traffic = &traffic
		}
		if content, ok := conditions["feature_value"]; ok {
			value.Value = content.(string)
		}
		if whitelist, ok := conditions["whitelist"]; ok {
			value.Whitelist = nil
			if err := json.Unmarshal(whitelist.([]byte), &value.Whitelist); err != nil {
				return err
			}
		}
	}
	return s.err
}

type server struct {
	t       *testing.T
	handler *Handler
	router  *gin.Engine
}

// demoFeature becomes feature 1 with the values 2 ("off", default) and 3 ("on").
const demoFeature = `{
	"name": "demo", "key": "demo_key", "namespace": "web", "valid": true, "blacklist": ["mallory"],
	"feature_values": [
		{"value": "off", "traffic": 600, "whitelist": ["alice"], "default": true},
		{"value": "on", "traffic": 300, "whitelist": ["bob"], "default": false}
	]
}`

// newServer starts the API with the given features already in the store.
func newServer(t *testing.T, features ...string) *server {
	t.Helper()
	store := &fakeStore{}
	for _, body := range features {
		feature := &model.Feature{}
		if err := json.Unmarshal([]byte(body), feature); err != nil {
			t.Fatal(err)
		}
		store.CreateFeature(context.Background(), feature)
	}
	h, err := NewHandler(store)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	h.RegisterRoutes(router)
	return &server{t: t, handler: h, router: router}
}

func (s *server) send(method, path, body string) *httptest.ResponseRecorder {
	s.t.Helper()
	recorder := httptest.NewRecorder()
	s.router.ServeHTTP(recorder, httptest.NewRequest(method, path, strings.NewReader(body)))
	return recorder
}

// ok sends a request that must succeed and decodes the response into rsp.
func (s *server) ok(method, path, body string, rsp interface{}) {
	s.t.Helper()
	recorder := s.send(method, path, body)
	if recorder.Code != http.StatusOK {
		s.t.Fatalf("%s %s %s: status %d, body %s", method, path, body, recorder.Code, recorder.Body)
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), rsp); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) feature(id uint64) *model.Feature {
	s.t.Helper()
	rsp := model.GetFeatureRsp{}
	s.ok("GET", fmt.Sprintf("/feature/%d", id), "", &rsp)
	return rsp.Feature
}

func (s *server) split(identity string) *model.SplitValue {
	s.t.Helper()
	rsp := model.SplitRsp{}
	s.ok("GET", "/split", fmt.Sprintf(`{"namespace": "web", "identity": %q, "feature_id": 1}`, identity), &rsp)
	if len(rsp.Values) != 1 {
		s.t.Fatalf("got %d values, want 1", len(rsp.Values))
	}
	return rsp.Values[0]
}

// refresh does what the cache does every second.
func (s *server) refresh() {
	s.t.Helper()
	if err := s.handler.cache.Load(); err != nil {
		s.t.Fatal(err)
	}
}

func TestNewHandlerFailsWithoutFeatures(t *testing.T) {
	if h, err := NewHandler(&fakeStore{err: errors.New("no database")}); h != nil || err == nil {
		t.Errorf("NewHandler() = %v, %v, want an error", h, err)
	}
}

func TestSplitWorksRightAfterStart(t *testing.T) {
	s := newServer(t, demoFeature)
	for identity, want := range map[string]string{"mallory": "off", "alice": "off", "bob": "on"} {
		if got := s.split(identity).Value; got != want {
			t.Errorf("identity %s: got %s, want %s", identity, got, want)
		}
	}
}

// Every request here must be answered with 400 and a reason, never with 500.
func TestBadRequests(t *testing.T) {
	create := func(values string) string {
		return `{"name": "n", "key": "k", "namespace": "web", "valid": true, "blacklist": ["mallory"], "feature_values": ` + values + `}`
	}
	tests := []struct {
		name, method, path, body, reason string
	}{
		{"create: invalid JSON", "POST", "/feature", `{`, "unexpected EOF"},
		{"create: no name", "POST", "/feature", `{}`, "feature name empty"},
		{"create: missing traffic", "POST", "/feature", create(`[{"value": "a", "default": true}]`), "traffic missing for feature value=a"},
		{"create: null value", "POST", "/feature", create(`[null]`), "feature value is null"},
		{"create: two defaults", "POST", "/feature", create(`[{"value": "a", "traffic": 1, "default": true}, {"value": "b", "traffic": 1, "default": true}]`), "only one feature value can be default, got 2"},
		{"create: duplicate value", "POST", "/feature", create(`[{"value": "a", "traffic": 1, "default": true}, {"value": "a", "traffic": 1}]`), "feature value=a already exists"},
		{"create: two whitelists", "POST", "/feature", create(`[{"value": "a", "traffic": 1, "default": true, "whitelist": ["x"]}, {"value": "b", "traffic": 1, "whitelist": ["x"]}]`), "identity=x is in more than one whitelist"},
		{"create: blacklist and whitelist", "POST", "/feature", create(`[{"value": "a", "traffic": 1, "default": true, "whitelist": ["mallory"]}]`), "identity=mallory is in both the blacklist and a whitelist"},
		{"create: traffic wraps around", "POST", "/feature", create(`[{"value": "a", "traffic": 4294967295, "default": true}, {"value": "b", "traffic": 1}]`), "traffic=4294967295 exceeds limit=1000"},

		{"get: unknown ID", "GET", "/feature/99", "", "record not found"},

		{"patch: unknown ID", "PATCH", "/feature/99", `{"valid": false}`, "record not found"},
		{"patch: new key", "PATCH", "/feature/1", `{"key": "other"}`, "feature key can not be changed"},
		{"patch: new namespace", "PATCH", "/feature/1", `{"namespace": "other"}`, "feature namespace can not be changed"},
		{"patch: whitelisted identity", "PATCH", "/feature/1", `{"blacklist": ["bob"]}`, "identity=bob is in both the blacklist and a whitelist"},

		{"add value: no feature_id", "POST", "/feature_value", `{"value": "new", "traffic": 1}`, "lack of feature_id"},
		{"add value: over the limit", "POST", "/feature_value", `{"feature_id": 1, "value": "new", "traffic": 101}`, "total traffic=1001 exceeds limit=1000"},
		{"add value: second default", "POST", "/feature_value", `{"feature_id": 1, "value": "new", "traffic": 1, "default": true}`, "can not create default value"},

		{"patch value: no feature_id", "PATCH", "/feature_value/3", `{"traffic": 1}`, "lack of feature_id"},
		{"patch value: over the limit", "PATCH", "/feature_value/3", `{"feature_id": 1, "traffic": 401}`, "total traffic=1001 exceeds limit=1000"},
		{"patch value: duplicate", "PATCH", "/feature_value/3", `{"feature_id": 1, "value": "off"}`, "feature value=off already exists"},
		{"patch value: default off on the default", "PATCH", "/feature_value/2", `{"feature_id": 1, "default": false}`, "a feature needs one default value, set default=true on another value instead"},
		{"patch value: blacklisted identity", "PATCH", "/feature_value/3", `{"feature_id": 1, "whitelist": ["mallory"]}`, "identity=mallory is in both the blacklist and a whitelist"},

		{"split: no namespace", "GET", "/split", `{"identity": "x"}`, "namespace empty"},
		{"split: no identity", "GET", "/split", `{"namespace": "web"}`, "identity empty"},
		{"split: unknown namespace", "GET", "/split", `{"namespace": "none", "identity": "x"}`, "not found features for namespace none"},
		{"split: unknown feature", "GET", "/split", `{"namespace": "web", "identity": "x", "feature_id": 99}`, "not found feature for id=99"},
	}
	s := newServer(t, demoFeature)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := s.send(tt.method, tt.path, tt.body)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400, body %s", recorder.Code, recorder.Body)
			}
			rsp := struct{ Error model.Error }{}
			if err := json.Unmarshal(recorder.Body.Bytes(), &rsp); err != nil {
				t.Fatal(err)
			}
			if rsp.Error.Code == 0 || rsp.Error.Reason != tt.reason {
				t.Errorf("error = %+v, want reason %q", rsp.Error, tt.reason)
			}
		})
	}
}

func TestCreateFeature(t *testing.T) {
	s := newServer(t)
	rsp := model.CreateFeatureRsp{}
	s.ok("POST", "/feature", demoFeature, &rsp)
	if rsp.FeatureID == nil || *rsp.FeatureID != 1 {
		t.Fatalf("feature_id = %v, want 1", rsp.FeatureID)
	}
	if got := s.feature(1); got.Name != "demo" || len(got.FeatureValues) != 2 {
		t.Errorf("stored feature = %+v", got)
	}
	s.refresh()
	if got := s.split("bob").Value; got != "on" {
		t.Errorf("split = %s, want on", got)
	}
}

func TestCreateFeatureValue(t *testing.T) {
	s := newServer(t, demoFeature)
	rsp := model.CreateFeatureValueRsp{}
	s.ok("POST", "/feature_value", `{"feature_id": 1, "value": "new", "traffic": 100}`, &rsp)
	if rsp.FeatureValueID == nil {
		t.Fatal("feature_value_id is null")
	}
	values := s.feature(1).FeatureValues
	got := values[len(values)-1]
	if got.ID != *rsp.FeatureValueID || got.Value != "new" || got.Default == nil || *got.Default {
		t.Errorf("stored value = %+v, response ID = %d", got, *rsp.FeatureValueID)
	}
}

func TestModifyFeature(t *testing.T) {
	tests := []struct {
		name, body string
		wantName   string
		wantValid  bool
		wantBlack  []string
	}{
		{"name only", `{"name": "renamed"}`, "renamed", true, []string{"mallory"}},
		{"turn off", `{"valid": false}`, "demo", false, []string{"mallory"}},
		{"replace blacklist", `{"blacklist": ["eve"]}`, "demo", true, []string{"eve"}},
		{"clear blacklist", `{"blacklist": []}`, "demo", true, []string{}},
		{"empty body", `{}`, "demo", true, []string{"mallory"}},
		{"nothing changes", demoFeature, "demo", true, []string{"mallory"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer(t, demoFeature)
			// The same request twice: the second one changes nothing and must succeed too.
			for i := 0; i < 2; i++ {
				s.ok("PATCH", "/feature/1", tt.body, &model.ModifyFeatureRsp{})
			}
			got := s.feature(1)
			if got.Name != tt.wantName || *got.Valid != tt.wantValid || !slices.Equal(got.Blacklist, tt.wantBlack) {
				t.Errorf("name = %s, valid = %t, blacklist = %v", got.Name, *got.Valid, got.Blacklist)
			}
		})
	}
}

func TestTurnFeatureOffAndOn(t *testing.T) {
	s := newServer(t, demoFeature)
	s.ok("PATCH", "/feature/1", `{"valid": false}`, &model.ModifyFeatureRsp{})
	s.refresh()
	if got := s.send("GET", "/split", `{"namespace": "web", "identity": "bob", "feature_id": 1}`).Code; got != http.StatusBadRequest {
		t.Errorf("split on a feature that is off: status = %d, want 400", got)
	}
	s.ok("PATCH", "/feature/1", `{"valid": true}`, &model.ModifyFeatureRsp{})
	s.refresh()
	if got := s.split("bob").Value; got != "on" {
		t.Errorf("split = %s, want on", got)
	}
}

func TestModifyFeatureValue(t *testing.T) {
	s := newServer(t, demoFeature)
	s.ok("PATCH", "/feature_value/3", `{"feature_id": 1, "value": "enabled", "traffic": 400, "whitelist": ["carol"]}`, &model.ModifyFeatureValueRsp{})
	got := s.feature(1).FeatureValues[1]
	if got.Value != "enabled" || *got.Traffic != 400 || !slices.Equal(got.Whitelist, []string{"carol"}) {
		t.Errorf("stored value = %+v", got)
	}
}

func TestModifyFeatureValueNotFound(t *testing.T) {
	// The second feature has ID 4 and the values 5 and 6.
	s := newServer(t, demoFeature, demoFeature)
	tests := []struct {
		name, path, body, reason string
	}{
		{"unknown value", "/feature_value/99", `{"feature_id": 1, "traffic": 1}`, "not found feature value id=99 in feature id=1"},
		{"value of another feature", "/feature_value/5", `{"feature_id": 1, "traffic": 1}`, "not found feature value id=5 in feature id=1"},
		{"unknown feature", "/feature_value/2", `{"feature_id": 99, "traffic": 1}`, "not found feature value id=2 in feature id=99"},
		{"nothing to change", "/feature_value/99", `{"feature_id": 1}`, "not found feature value id=99 in feature id=1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := s.send("PATCH", tt.path, tt.body)
			rsp := model.ModifyFeatureValueRsp{}
			if err := json.Unmarshal(recorder.Body.Bytes(), &rsp); err != nil {
				t.Fatal(err)
			}
			want := model.Error{Code: constant.FeatureValueNotFound, Reason: tt.reason}
			if recorder.Code != http.StatusNotFound || rsp.Error != want {
				t.Errorf("status = %d, error = %+v, want 404 and %+v", recorder.Code, rsp.Error, want)
			}
		})
	}
}

func TestModifyFeatureValueDefault(t *testing.T) {
	tests := []struct {
		name, path, body string
		wantDefault      uint64
	}{
		{"move the default", "/feature_value/3", `{"feature_id": 1, "default": true}`, 3},
		{"true on the default", "/feature_value/2", `{"feature_id": 1, "default": true}`, 2},
		{"false on another value", "/feature_value/3", `{"feature_id": 1, "default": false}`, 2},
		{"left out", "/feature_value/3", `{"feature_id": 1, "traffic": 1}`, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer(t, demoFeature)
			s.ok("PATCH", tt.path, tt.body, &model.ModifyFeatureValueRsp{})
			for _, value := range s.feature(1).FeatureValues {
				if got, want := *value.Default, value.ID == tt.wantDefault; got != want {
					t.Errorf("value %d: default = %t, want %t", value.ID, got, want)
				}
			}
			// Blacklisted identities get the default value.
			s.refresh()
			if got := s.split("mallory").ValueID; got != tt.wantDefault {
				t.Errorf("split returned value %d, want %d", got, tt.wantDefault)
			}
		})
	}
}

func TestCreateFeatureValid(t *testing.T) {
	tests := []struct {
		name, valid string
		want        bool
	}{
		{"left out", ``, true},
		{"true", `"valid": true,`, true},
		{"false", `"valid": false,`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newServer(t)
			s.ok("POST", "/feature", strings.Replace(demoFeature, `"valid": true,`, tt.valid, 1), &model.CreateFeatureRsp{})
			if got := *s.feature(1).Valid; got != tt.want {
				t.Errorf("valid = %t, want %t", got, tt.want)
			}
		})
	}
}

func TestGetFeatureListFilters(t *testing.T) {
	// IDs are 1, 4 and 7, because values use the same counter.
	s := newServer(t, demoFeature,
		strings.NewReplacer(`"demo"`, `"other"`, `"demo_key"`, `"other_key"`).Replace(demoFeature),
		strings.NewReplacer(`"web"`, `"app"`, `"valid": true`, `"valid": false`).Replace(demoFeature))
	tests := []struct {
		body string
		want []uint64
	}{
		{`{}`, []uint64{1, 4, 7}},
		{`{"namespace": "web"}`, []uint64{1, 4}},
		{`{"namespace": "app"}`, []uint64{7}},
		{`{"namespace": "we"}`, []uint64{}},
		{`{"namespace": "web", "name": "oth"}`, []uint64{4}},
		{`{"key": "demo"}`, []uint64{1, 7}},
		{`{"valid": false}`, []uint64{7}},
		{`{"ids": [1, 7], "namespace": "app"}`, []uint64{7}},
	}
	for _, tt := range tests {
		t.Run(tt.body, func(t *testing.T) {
			rsp := model.GetFeatureListRsp{}
			s.ok("GET", "/features", tt.body, &rsp)
			ids := []uint64{}
			for _, feature := range rsp.Features {
				ids = append(ids, feature.ID)
			}
			if !slices.Equal(ids, tt.want) {
				t.Errorf("got %v, want %v", ids, tt.want)
			}
		})
	}
}
