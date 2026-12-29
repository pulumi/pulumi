// Copyright 2026, Pulumi Corporation.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package refprovider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource/asset"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/pulumi/pulumi/sdk/v3/go/propertyrpc"
	pulumirpc "github.com/pulumi/pulumi/sdk/v3/proto/go"
)

// ItemRecord is the live backend state stored for a single kv:index:Item.
type ItemRecord struct {
	Namespace     string
	Key           string
	KeySecret     bool
	Value         string
	ValueSecret   bool
	Tag           string
	HasTag        bool
	TagSecret     bool
	TagNull       bool
	ContentHash   string
	ContentSecret bool
	ETag          string
}

// PutItem inserts or overwrites an item directly in the store (for simulating
// out-of-band drift or pre-existing resources to import in tests).
func (s *Store) PutItem(ns, id string, rec ItemRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items[ns] == nil {
		s.items[ns] = map[string]ItemRecord{}
	}
	rec.Namespace = ns
	s.items[ns][id] = rec
}

// DeleteItem removes an item directly from the store (for simulating out-of-band deletion).
func (s *Store) DeleteItem(ns, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items[ns], id)
}

// GetItem fetches an item directly from the store for test assertions.
func (s *Store) GetItem(ns, id string) (ItemRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.items[ns][id]
	return rec, ok
}

// [spec:check]
func (p *Provider) Check(
	_ context.Context, req *pulumirpc.CheckRequest,
) (*pulumirpc.CheckResponse, error) {
	news, err := propertyrpc.Unmarshal(req.GetNews())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding inputs: %v", err)
	}
	olds, err := propertyrpc.Unmarshal(req.GetOlds())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding old inputs: %v", err)
	}

	checked := news.AsMap()
	var failures []*pulumirpc.CheckFailure

	// Validate required "value" property while tolerating Unknown during preview.
	if val, ok := checked["value"]; !ok || val.IsNull() {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: "value",
			Reason:   `missing required property "value"`,
		})
	} else if !validateKnownString(val) {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: "value",
			Reason:   `"value" must be a string`,
		})
	}

	// Deterministically default "key" when omitted, honoring CheckRequest.autonaming.
	if k, ok := checked["key"]; !ok || k.IsNull() {
		if autoKey, failure := resolveAutoKey(req, olds); failure != nil {
			failures = append(failures, failure)
		} else {
			checked["key"] = autoKey
		}
	} else if !validateKnownString(k) {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: "key",
			Reason:   `"key" must be a string`,
		})
	}

	// Validate optional "tag" (string) and "content" (Asset) when present and non-null.
	if tag, ok := checked["tag"]; ok && !tag.IsNull() && !validateKnownString(tag) {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: "tag",
			Reason:   `"tag" must be a string`,
		})
	}
	if content, ok := checked["content"]; ok && !content.IsNull() && !content.IsComputed() && !content.IsAsset() {
		failures = append(failures, &pulumirpc.CheckFailure{
			Property: "content",
			Reason:   `"content" must be an Asset`,
		})
	}

	return &pulumirpc.CheckResponse{
		Inputs:   propertyrpc.Marshal(property.NewMap(checked)),
		Failures: failures,
	}, nil
}

// [/spec:check]

// [spec:autonaming]
func resolveAutoKey(
	req *pulumirpc.CheckRequest, olds property.Map,
) (property.Value, *pulumirpc.CheckFailure) {
	// Preserve a previously checked key on in-place updates.
	if oldKey, hadOld := olds.GetOk("key"); hadOld && oldKey.IsString() {
		return oldKey, nil
	}

	if auto := req.GetAutonaming(); auto != nil {
		switch auto.GetMode() {
		case pulumirpc.CheckRequest_AutonamingOptions_DISABLE:
			// kv:index:Item requires a physical key (not server-allocated), so fail when disabled.
			return property.Value{}, &pulumirpc.CheckFailure{
				Property: "key",
				Reason:   `missing required property "key" (autonaming is disabled)`,
			}
		case pulumirpc.CheckRequest_AutonamingOptions_ENFORCE:
			proposed := auto.GetProposedName()
			if proposed == "" {
				return property.Value{}, &pulumirpc.CheckFailure{
					Property: "key",
					Reason:   `autonaming mode ENFORCE requires a non-empty proposed_name`,
				}
			}
			return property.New(proposed), nil
		case pulumirpc.CheckRequest_AutonamingOptions_PROPOSE:
			if proposed := auto.GetProposedName(); proposed != "" {
				return property.New(proposed), nil
			}
		}
	}

	// Default strategy: deterministic suffix derived from randomSeed.
	suffix := hex.EncodeToString(req.GetRandomSeed())
	if len(suffix) > 8 {
		suffix = suffix[:8]
	}
	return property.New(fmt.Sprintf("%s-%s", req.GetName(), suffix)), nil
}

// [/spec:autonaming]

// [spec:diff]
func (p *Provider) Diff(
	_ context.Context, req *pulumirpc.DiffRequest,
) (*pulumirpc.DiffResponse, error) {
	olds, err := propertyrpc.Unmarshal(req.GetOlds())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding old state: %v", err)
	}
	news, err := propertyrpc.Unmarshal(req.GetNews())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding new inputs: %v", err)
	}

	detailed := map[string]*pulumirpc.PropertyDiff{}
	var diffs, replaces []string

	for _, prop := range []string{"key", "value", "tag", "content"} {
		// kv:index:Item has flat top-level keys; providers with nested schemas should parse PropertyPath.
		if slices.Contains(req.GetIgnoreChanges(), prop) {
			continue
		}
		oldVal, hasOld := olds.GetOk(prop)
		newVal, hasNew := news.GetOk(prop)
		if !hasOld && !hasNew {
			continue
		}
		if hasOld && hasNew && !newVal.IsComputed() {
			if prop == "content" && assetsEqual(oldVal, newVal) {
				continue
			}
			if prop != "content" && oldVal.Equals(newVal) {
				continue
			}
		}

		// "key" is immutable on the backend and requires replacement when its physical value
		// changes; a secret-annotation-only toggle on the same key updates in place.
		isReplace := prop == "key" &&
			(!hasOld || !hasNew || !oldVal.WithSecret(false).Equals(newVal.WithSecret(false)))
		kind := propertyDiffKind(hasOld, hasNew, isReplace)
		detailed[prop] = &pulumirpc.PropertyDiff{Kind: kind}
		diffs = append(diffs, prop)
		if isReplace {
			replaces = append(replaces, prop)
		}
	}

	sort.Strings(diffs)
	sort.Strings(replaces)
	changes := pulumirpc.DiffResponse_DIFF_NONE
	if len(diffs) > 0 {
		changes = pulumirpc.DiffResponse_DIFF_SOME
	}
	return &pulumirpc.DiffResponse{
		Changes:         changes,
		Diffs:           diffs,
		Replaces:        replaces,
		HasDetailedDiff: true,
		DetailedDiff:    detailed,
	}, nil
}

// [/spec:diff]

// [spec:create]
func (p *Provider) Create(
	_ context.Context, req *pulumirpc.CreateRequest,
) (*pulumirpc.CreateResponse, error) {
	props, err := propertyrpc.Unmarshal(req.GetProperties())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding create properties: %v", err)
	}

	ns := p.Namespace()
	out := props.AsMap()
	out["namespace"] = property.New(ns)

	// During preview, do not mutate external state; return Unknown for server-computed fields.
	if req.GetPreview() {
		out["etag"] = property.New(property.Computed)
		return &pulumirpc.CreateResponse{
			Properties: propertyrpc.Marshal(property.NewMap(out)),
		}, nil
	}

	p.store.mu.Lock()
	p.store.next++
	id := fmt.Sprintf("%s/item-%d", ns, p.store.next)
	rec := recordFromProps(ns, props, "etag-1")
	if p.store.items[ns] == nil {
		p.store.items[ns] = map[string]ItemRecord{}
	}
	p.store.items[ns][id] = rec
	p.store.mu.Unlock()

	out["etag"] = property.New(rec.ETag)

	// Simulate an object that was created on the platform but failed a post-create readiness check.
	if rec.Value == "fail-init" {
		st, detailErr := status.New(codes.Unknown, "resource initialization failed").WithDetails(
			&pulumirpc.ErrorResourceInitFailed{
				Id:         id,
				Properties: propertyrpc.Marshal(property.NewMap(out)),
				Reasons:    []string{"item did not become ready after creation"},
			},
		)
		if detailErr != nil {
			return nil, detailErr
		}
		return nil, st.Err()
	}

	return &pulumirpc.CreateResponse{
		Id:         id,
		Properties: propertyrpc.Marshal(property.NewMap(out)),
	}, nil
}

// [/spec:create]

// [spec:update]
func (p *Provider) Update(
	_ context.Context, req *pulumirpc.UpdateRequest,
) (*pulumirpc.UpdateResponse, error) {
	olds, err := propertyrpc.Unmarshal(req.GetOlds())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding old state: %v", err)
	}
	news, err := propertyrpc.Unmarshal(req.GetNews())
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "decoding update inputs: %v", err)
	}

	ns := p.Namespace()
	out := news.AsMap()
	// Honor ignoreChanges by keeping prior values for ignored top-level properties.
	for _, prop := range req.GetIgnoreChanges() {
		if oldVal, ok := olds.GetOk(prop); ok {
			out[prop] = oldVal
		} else {
			delete(out, prop)
		}
	}
	effective := property.NewMap(out)
	out["namespace"] = property.New(ns)

	if req.GetPreview() {
		out["etag"] = property.New(property.Computed)
		return &pulumirpc.UpdateResponse{
			Properties: propertyrpc.Marshal(property.NewMap(out)),
		}, nil
	}

	etag := computeETag(effective)
	rec := recordFromProps(ns, effective, etag)

	p.store.mu.Lock()
	if p.store.items[ns] == nil {
		p.store.items[ns] = map[string]ItemRecord{}
	}
	p.store.items[ns][req.GetId()] = rec
	p.store.mu.Unlock()

	out["etag"] = property.New(etag)
	return &pulumirpc.UpdateResponse{
		Properties: propertyrpc.Marshal(property.NewMap(out)),
	}, nil
}

// [/spec:update]

// [spec:read]
func (p *Provider) Read(
	_ context.Context, req *pulumirpc.ReadRequest,
) (*pulumirpc.ReadResponse, error) {
	ns := p.Namespace()
	p.store.mu.Lock()
	rec, ok := p.store.items[ns][req.GetId()]
	p.store.mu.Unlock()

	// Signal "not found" by returning both an empty ID and nil properties.
	if !ok {
		return &pulumirpc.ReadResponse{Id: ""}, nil
	}

	valProp := property.New(rec.Value).WithSecret(rec.ValueSecret)
	inputs := map[string]property.Value{
		"key":   property.New(rec.Key).WithSecret(rec.KeySecret),
		"value": valProp,
	}
	if rec.HasTag {
		var tagProp property.Value
		if rec.TagNull {
			tagProp = property.Value{}.WithSecret(rec.TagSecret)
		} else {
			tagProp = property.New(rec.Tag).WithSecret(rec.TagSecret)
		}
		inputs["tag"] = tagProp
	}
	if rec.ContentHash != "" {
		// Return the elided Asset envelope by hash; the engine restores literal
		// asset contents from prior state when the hash matches (real providers
		// returning newly imported or out-of-band changed content emit a full Asset).
		inputs["content"] = property.New(&asset.Asset{Hash: rec.ContentHash}).WithSecret(rec.ContentSecret)
	}

	outputs := make(map[string]property.Value, len(inputs)+2)
	maps.Copy(outputs, inputs)
	outputs["namespace"] = property.New(rec.Namespace)
	outputs["etag"] = property.New(rec.ETag)

	return &pulumirpc.ReadResponse{
		Id:         req.GetId(),
		Inputs:     propertyrpc.Marshal(property.NewMap(inputs)),
		Properties: propertyrpc.Marshal(property.NewMap(outputs)),
	}, nil
}

// [/spec:read]

// [spec:delete]
func (p *Provider) Delete(
	_ context.Context, req *pulumirpc.DeleteRequest,
) (*emptypb.Empty, error) {
	ns := p.Namespace()
	p.store.mu.Lock()
	// Deleting a resource that is already absent is a no-op (idempotent).
	delete(p.store.items[ns], req.GetId())
	p.store.mu.Unlock()
	return &emptypb.Empty{}, nil
}

// [/spec:delete]

// [spec:list]
func (p *Provider) List(
	req *pulumirpc.ListRequest,
	stream grpc.ServerStreamingServer[pulumirpc.ListResponse],
) error {
	if req.GetToken() != "kv:index:Item" {
		return status.Errorf(codes.InvalidArgument, "unsupported resource token %q", req.GetToken())
	}
	limit := req.GetLimit()
	pageSize := req.GetPageSize()
	if limit < 0 || pageSize < 0 {
		return status.Errorf(codes.InvalidArgument, "limit and page_size must be non-negative")
	}

	query, err := propertyrpc.Unmarshal(req.GetQuery())
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "decoding list query: %v", err)
	}

	// If any filter value is Unknown, return a single Computed message alone and end the stream.
	var filterTag string
	var hasTagFilter bool
	if tagVal, ok := query.GetOk("tag"); ok && !tagVal.IsNull() {
		if tagVal.IsComputed() {
			return stream.Send(&pulumirpc.ListResponse{
				Response: &pulumirpc.ListResponse_Computed_{
					Computed: &pulumirpc.ListResponse_Computed{},
				},
			})
		}
		if !tagVal.IsString() {
			return status.Errorf(codes.InvalidArgument, `query filter "tag" must be a string`)
		}
		filterTag = tagVal.AsString()
		hasTagFilter = true
	}

	offset := 0
	if tok := req.GetContinuationToken(); tok != "" {
		parts := strings.Split(tok, ":")
		if len(parts) != 2 {
			return status.Errorf(codes.InvalidArgument, "invalid continuation_token %q", tok)
		}
		parsedOffset, offErr := strconv.Atoi(parts[0])
		origLimit, limErr := strconv.ParseInt(parts[1], 10, 64)
		if offErr != nil || limErr != nil || parsedOffset < 0 {
			return status.Errorf(codes.InvalidArgument, "invalid continuation_token %q", tok)
		}
		if origLimit != limit {
			return status.Errorf(
				codes.InvalidArgument,
				"continuation limit %d does not match initial limit %d",
				limit, origLimit,
			)
		}
		offset = parsedOffset
	}

	ns := p.Namespace()
	p.store.mu.Lock()
	ids := make([]string, 0, len(p.store.items[ns]))
	records := make(map[string]ItemRecord, len(p.store.items[ns]))
	for id, rec := range p.store.items[ns] {
		if hasTagFilter && (!rec.HasTag || rec.TagNull || rec.Tag != filterTag) {
			continue
		}
		ids = append(ids, id)
		records[id] = rec
	}
	p.store.mu.Unlock()
	sort.Strings(ids)

	// Cap total results by limit (0 means unbounded).
	if limit > 0 && int64(len(ids)) > limit {
		ids = ids[:limit]
	}
	if offset >= len(ids) {
		return nil
	}

	end := len(ids)
	if pageSize > 0 && offset+int(pageSize) < end {
		end = offset + int(pageSize)
	}

	// Emit zero or more Result messages (with directly Read-importable IDs),
	// followed by at most one terminal Continuation message if more items remain.
	for _, id := range ids[offset:end] {
		if err := stream.Send(&pulumirpc.ListResponse{
			Response: &pulumirpc.ListResponse_Result_{
				Result: &pulumirpc.ListResponse_Result{
					Id:   id,
					Name: records[id].Key,
				},
			},
		}); err != nil {
			return err
		}
	}
	if end < len(ids) {
		return stream.Send(&pulumirpc.ListResponse{
			Response: &pulumirpc.ListResponse_Continuation_{
				Continuation: &pulumirpc.ListResponse_Continuation{
					ContinuationToken: fmt.Sprintf("%d:%d", end, limit),
				},
			},
		})
	}
	return nil
}

// [/spec:list]

func recordFromProps(ns string, props property.Map, etag string) ItemRecord {
	val, _, _, valSecret := inspectOptionalString(props, "value")
	key, _, _, keySecret := inspectOptionalString(props, "key")
	tag, hasTag, tagNull, tagSecret := inspectOptionalString(props, "tag")
	contentHash := ""
	contentSecret := false
	if c, ok := props.GetOk("content"); ok && c.IsAsset() {
		contentHash = c.AsAsset().Hash
		contentSecret = c.IsSecret()
	}
	return ItemRecord{
		Namespace:     ns,
		Key:           key,
		KeySecret:     keySecret,
		Value:         val,
		ValueSecret:   valSecret,
		Tag:           tag,
		HasTag:        hasTag,
		TagSecret:     tagSecret,
		TagNull:       tagNull,
		ContentHash:   contentHash,
		ContentSecret: contentSecret,
		ETag:          etag,
	}
}

func computeETag(props property.Map) string {
	val, _, _, _ := inspectOptionalString(props, "value")
	tag, _, _, _ := inspectOptionalString(props, "tag")
	contentHash := ""
	if c, ok := props.GetOk("content"); ok && c.IsAsset() {
		contentHash = c.AsAsset().Hash
	}
	sum := sha256.Sum256([]byte(val + "|" + tag + "|" + contentHash))
	return "etag-" + hex.EncodeToString(sum[:4])
}
