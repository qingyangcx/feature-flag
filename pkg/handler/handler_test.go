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

	"github.com/iterate-daily/feature-flag/pkg/constant"
	"github.com/iterate-daily/feature-flag/pkg/logger"
	"github.com/iterate-daily/feature-flag/pkg/model"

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
	txMu     sync.Mutex // held during a transaction, like the lock on a feature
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

type inTransaction struct{}

func (s *fakeStore) Transaction(ctx context.Context, fn func(ctx context.Context) error) error {
	s.txMu.Lock()
	defer s.txMu.Unlock()
	return fn(context.WithValue(ctx, inTransaction{}, true))
}

func (s *fakeStore) LockFeature(ctx context.Context, id uint64) (*model.Feature, error) {
	if ctx.Value(inTransaction{}) == nil {
		return nil, errors.New("LockFeature needs a transaction")
	}
	return s.GetFeature(ctx, id)
}

func (s *fakeStore) CreateFeature(_ context.Context, feature *model.Feature) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if feature.Valid == nil {
		return errors.New("column 'valid' cannot be null")
	}
	if feature.ID == 0 {
		feature.ID = s.newID()
	}
	for _, value := range feature.FeatureValues {
		if value.ID == 0 {
			value.ID = s.newID()
		}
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

func (s *fakeStore) GetFeature(_ context.Context, id uint64) (*model.Feature, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return nil, s.err
	}
	found := s.find(id)
	if found == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return clone(found), nil
}

func (s *fakeStore) GetFeatureList1(map[string]interface{}) ([]*model.Feature, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.filter(func(feature *model.Feature) bool { return *feature.Valid })
}

// like matches a "like ? escape '!'" condition for a pattern of the form %text%.
func like(text string, pattern interface{}) bool {
	inner := strings.TrimSuffix(strings.TrimPrefix(pattern.(string), "%"), "%")
	plain := strings.NewReplacer("!!", "!", "!%", "%", "!_", "_").Replace(inner)
	return strings.Contains(text, plain) && !strings.ContainsAny(strings.NewReplacer("!%", "", "!_", "").Replace(inner), "%_")
}

func (s *fakeStore) GetFeatureList2(_ context.Context, conditions [][2]interface{}) ([]*model.Feature, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.filter(func(feature *model.Feature) bool {
		for _, condition := range conditions {
			ok := false
			switch condition[0] {
			case "id in ?":
				ok = slices.Contains(condition[1].([]uint64), feature.ID)
			case "name like ? escape '!'":
				ok = like(feature.Name, condition[1])
			case "feature_key like ? escape '!'":
				ok = like(feature.Key, condition[1])
			case "namespace = ?":
				// MySQL ignores case here.
				ok = strings.EqualFold(feature.Namespace, condition[1].(string))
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
	if featureValue.ID == 0 {
		featureValue.ID = s.newID()
	}
	value := *featureValue
	feature := s.find(*featureValue.FeatureID)
	feature.FeatureValues = append(feature.FeatureValues, &value)
	return s.err
}

func (s *fakeStore) ModifyFeatureValue(_ context.Context, id uint64, conditions map[string]interface{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, feature := range s.features {
		for _, value := range feature.FeatureValues {
			if value.ID != id {
				continue
			}
			for column, content := range conditions {
				switch column {
				case "default":
					isDefault := content.(bool)
					value.Default = &isDefault
				case "traffic":
					traffic := content.(uint32)
					value.Traffic = &traffic
				case "feature_value":
					value.Value = content.(string)
				case "whitelist":
					value.Whitelist = nil
					if err := json.Unmarshal(content.([]byte), &value.Whitelist); err != nil {
						return err
					}
				default:
					return fmt.Errorf("unexpected column %s", column)
				}
			}
		}
	}
	return s.err
}

type server struct {
	t       *testing.T
	store   *fakeStore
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
	return &server{t: t, store: store, handler: h, router: router}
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

// fails sends a request that must be answered with the status and error.
func (s *server) fails(t *testing.T, status int, want model.Error, method, path, body string) {
	t.Helper()
	recorder := s.send(method, path, body)
	rsp := struct{ Error model.Error }{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &rsp); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != status || rsp.Error != want {
		t.Errorf("status = %d, error = %+v, want %d and %+v", recorder.Code, rsp.Error, status, want)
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
		{"create: no namespace", "POST", "/feature", `{"name": "n", "key": "k"}`, "feature namespace empty"},
		{"create: name too long", "POST", "/feature", `{"name": "` + strings.Repeat("é", 256) + `", "key": "k", "namespace": "web"}`, "feature name has 256 characters, limit=255"},
		{"create: emoji in key", "POST", "/feature", `{"name": "n", "key": "😀", "namespace": "web"}`, "feature key has a character that is not supported, for example an emoji"},
		{"create: value too long", "POST", "/feature", create(`[{"value": "` + strings.Repeat("a", 256) + `", "traffic": 1, "default": true}]`), "feature value has 256 characters, limit=255"},
		{"create: whitelist too long", "POST", "/feature", create(`[{"value": "a", "traffic": 1, "default": true, "whitelist": ["` + strings.Repeat("a", 19997) + `"]}]`), "whitelist has 20001 characters as JSON, limit=20000"},
		{"create: missing traffic", "POST", "/feature", create(`[{"value": "a", "default": true}]`), "traffic missing for feature value=a"},
		{"create: null value", "POST", "/feature", create(`[null]`), "feature value is null"},
		{"create: two defaults", "POST", "/feature", create(`[{"value": "a", "traffic": 1, "default": true}, {"value": "b", "traffic": 1, "default": true}]`), "only one feature value can be default, got 2"},
		{"create: duplicate value", "POST", "/feature", create(`[{"value": "a", "traffic": 1, "default": true}, {"value": "a", "traffic": 1}]`), "feature value=a already exists"},
		{"create: two whitelists", "POST", "/feature", create(`[{"value": "a", "traffic": 1, "default": true, "whitelist": ["x"]}, {"value": "b", "traffic": 1, "whitelist": ["x"]}]`), "identity=x is in more than one whitelist"},
		{"create: blacklist and whitelist", "POST", "/feature", create(`[{"value": "a", "traffic": 1, "default": true, "whitelist": ["mallory"]}]`), "identity=mallory is in both the blacklist and a whitelist"},
		{"create: traffic wraps around", "POST", "/feature", create(`[{"value": "a", "traffic": 4294967295, "default": true}, {"value": "b", "traffic": 1}]`), "traffic=4294967295 exceeds limit=1000"},

		{"patch: new key", "PATCH", "/feature/1", `{"key": "other"}`, "feature key can not be changed"},
		{"patch: new namespace", "PATCH", "/feature/1", `{"namespace": "other"}`, "feature namespace can not be changed"},
		{"patch: name too long", "PATCH", "/feature/1", `{"name": "` + strings.Repeat("a", 256) + `"}`, "feature name has 256 characters, limit=255"},
		{"patch: blacklist too long", "PATCH", "/feature/1", `{"blacklist": ["` + strings.Repeat("a", 1997) + `"]}`, "blacklist has 2001 characters as JSON, limit=2000"},
		{"patch: emoji in blacklist", "PATCH", "/feature/1", `{"blacklist": ["😀"]}`, "blacklist has a character that is not supported, for example an emoji"},
		{"patch: whitelisted identity", "PATCH", "/feature/1", `{"blacklist": ["bob"]}`, "identity=bob is in both the blacklist and a whitelist"},

		{"add value: no feature_id", "POST", "/feature_value", `{"value": "new", "traffic": 1}`, "lack of feature_id"},
		{"add value: over the limit", "POST", "/feature_value", `{"feature_id": 1, "value": "new", "traffic": 101}`, "total traffic=1001 exceeds limit=1000"},
		{"add value: emoji", "POST", "/feature_value", `{"feature_id": 1, "value": "😀", "traffic": 1}`, "feature value has a character that is not supported, for example an emoji"},
		{"add value: second default", "POST", "/feature_value", `{"feature_id": 1, "value": "new", "traffic": 1, "default": true}`, "can not create default value"},

		{"patch value: no feature_id", "PATCH", "/feature_value/3", `{"traffic": 1}`, "lack of feature_id"},
		{"patch value: over the limit", "PATCH", "/feature_value/3", `{"feature_id": 1, "traffic": 401}`, "total traffic=1001 exceeds limit=1000"},
		{"patch value: too long", "PATCH", "/feature_value/3", `{"feature_id": 1, "value": "` + strings.Repeat("a", 256) + `"}`, "feature value has 256 characters, limit=255"},
		{"patch value: emoji in whitelist", "PATCH", "/feature_value/3", `{"feature_id": 1, "whitelist": ["😀"]}`, "whitelist has a character that is not supported, for example an emoji"},
		{"patch value: duplicate", "PATCH", "/feature_value/3", `{"feature_id": 1, "value": "off"}`, "feature value=off already exists"},
		{"patch value: default off on the default", "PATCH", "/feature_value/2", `{"feature_id": 1, "default": false}`, "a feature needs one default value, set default=true on another value instead"},
		{"patch value: blacklisted identity", "PATCH", "/feature_value/3", `{"feature_id": 1, "whitelist": ["mallory"]}`, "identity=mallory is in both the blacklist and a whitelist"},

		{"split: no namespace", "GET", "/split", `{"identity": "x"}`, "namespace empty"},
		{"split: no identity", "GET", "/split", `{"namespace": "web"}`, "identity empty"},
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
	if got := s.send("GET", "/split", `{"namespace": "web", "identity": "bob", "feature_id": 1}`).Code; got != http.StatusNotFound {
		t.Errorf("split on a feature that is off: status = %d, want 404", got)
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

func TestNotFound(t *testing.T) {
	// The second feature has ID 4 and the values 5 and 6.
	s := newServer(t, demoFeature, demoFeature)
	tests := []struct {
		name, method, path, body string
		want                     model.Error
	}{
		{"get", "GET", "/feature/99", "", model.Error{Code: constant.FeatureNotFound, Reason: "not found feature for id=99"}},
		{"get ID 0", "GET", "/feature/0", "", model.Error{Code: constant.FeatureNotFound, Reason: "not found feature for id=0"}},
		{"patch", "PATCH", "/feature/99", `{"valid": false}`, model.Error{Code: constant.FeatureNotFound, Reason: "not found feature for id=99"}},
		{"add value", "POST", "/feature_value", `{"feature_id": 99, "value": "new", "traffic": 1}`, model.Error{Code: constant.FeatureNotFound, Reason: "not found feature for id=99"}},
		{"patch value: unknown feature", "PATCH", "/feature_value/2", `{"feature_id": 99, "traffic": 1}`, model.Error{Code: constant.FeatureNotFound, Reason: "not found feature for id=99"}},
		{"patch value: unknown value", "PATCH", "/feature_value/99", `{"feature_id": 1, "traffic": 1}`, model.Error{Code: constant.FeatureValueNotFound, Reason: "not found feature value id=99 in feature id=1"}},
		{"patch value: value of another feature", "PATCH", "/feature_value/5", `{"feature_id": 1, "traffic": 1}`, model.Error{Code: constant.FeatureValueNotFound, Reason: "not found feature value id=5 in feature id=1"}},
		{"patch value: nothing to change", "PATCH", "/feature_value/99", `{"feature_id": 1}`, model.Error{Code: constant.FeatureValueNotFound, Reason: "not found feature value id=99 in feature id=1"}},
		{"split: namespace", "GET", "/split", `{"namespace": "none", "identity": "x"}`, model.Error{Code: constant.FeatureNotFound, Reason: "not found features for namespace none"}},
		{"split: feature", "GET", "/split", `{"namespace": "web", "identity": "x", "feature_id": 99}`, model.Error{Code: constant.FeatureNotFound, Reason: "not found feature for id=99"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s.fails(t, http.StatusNotFound, tt.want, tt.method, tt.path, tt.body)
		})
	}
}

// Database errors are logged. The caller only learns that something went wrong.
func TestDatabaseErrorsAreHidden(t *testing.T) {
	s := newServer(t, demoFeature)
	s.store.err = errors.New("Error 1146: Table 'feature' doesn't exist")
	tests := []struct {
		name, method, path, body string
	}{
		{"create", "POST", "/feature", demoFeature},
		{"get", "GET", "/feature/1", ""},
		{"list", "GET", "/features", `{}`},
		{"patch", "PATCH", "/feature/1", `{"name": "new"}`},
		{"add value", "POST", "/feature_value", `{"feature_id": 1, "value": "new", "traffic": 1}`},
		{"patch value", "PATCH", "/feature_value/3", `{"feature_id": 1, "traffic": 1}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := model.Error{Code: constant.InternalError, Reason: "internal error"}
			s.fails(t, http.StatusInternalServerError, want, tt.method, tt.path, tt.body)
		})
	}
}

func TestIDsFromTheCallerAreIgnored(t *testing.T) {
	s := newServer(t, demoFeature)
	created := model.CreateFeatureRsp{}
	s.ok("POST", "/feature", `{"id": 1, "name": "n", "key": "k", "namespace": "web", "create_time": "2001-01-01T00:00:00Z",
		"feature_values": [{"id": 2, "feature_id": 1, "value": "a", "traffic": 1, "default": true}]}`, &created)
	if *created.FeatureID != 4 {
		t.Errorf("feature_id = %d, want 4", *created.FeatureID)
	}
	got := s.feature(4)
	if got.FeatureValues[0].ID != 5 || !got.CreateTime.IsZero() {
		t.Errorf("value ID = %d, create_time = %v, want a new ID and no time", got.FeatureValues[0].ID, got.CreateTime)
	}
	added := model.CreateFeatureValueRsp{}
	s.ok("POST", "/feature_value", `{"id": 2, "feature_id": 1, "value": "new", "traffic": 1}`, &added)
	if *added.FeatureValueID != 6 {
		t.Errorf("feature_value_id = %d, want 6", *added.FeatureValueID)
	}
}

// Parallel requests must not get past a check together.
func TestParallelRequestsKeepTrafficLimit(t *testing.T) {
	s := newServer(t, demoFeature) // 100 left
	var group sync.WaitGroup
	for i := 0; i < 20; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			s.send("POST", "/feature_value", fmt.Sprintf(`{"feature_id": 1, "value": "new-%d", "traffic": 60}`, i))
		}()
	}
	group.Wait()
	if got := len(s.feature(1).FeatureValues); got != 3 {
		t.Errorf("feature has %d values, want 3", got)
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
		{`{"namespace": "WEB"}`, []uint64{}},
		{`{"key": "demo_key"}`, []uint64{1, 7}},
		{`{"key": "demo%"}`, []uint64{}},
		{`{"name": "d_mo"}`, []uint64{}},
		{`{"name": "😀"}`, []uint64{}},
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
