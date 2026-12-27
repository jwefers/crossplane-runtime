package reference

import (
	"context"
	"testing"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"github.com/google/go-cmp/cmp"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource/fake"
	"github.com/crossplane/crossplane-runtime/v2/pkg/test"
)

// getAsExternalNameTarget populates the fetched object so it resolves to an
// id derived from the requested name, e.g. target "alpha" to "id-alpha".
func getAsExternalNameTarget(_ context.Context, key client.ObjectKey, obj client.Object) error {
	meta.SetExternalName(obj, "id-"+key.Name)

	return nil
}

func neverGetClient() *test.MockClient {
	return &test.MockClient{MockGet: test.NewMockGetFn(errors.New("unexpected call to Get"))}
}

func TestMultiResolutionRequestIsNoOp(t *testing.T) {
	alwaysPolicy := xpv2.ResolvePolicyAlways
	alwaysRef := xpv2.Reference{Name: "alpha", Policy: &xpv2.Policy{Resolve: &alwaysPolicy}}

	cases := map[string]struct {
		req  MultiResolutionRequest
		want bool
	}{
		"ValuesShrink": {
			req:  MultiResolutionRequest{CurrentValues: []string{"id-alpha", "id-beta"}, References: []xpv2.Reference{{Name: "alpha"}}},
			want: false,
		},
		"ValuesGrow": {
			req:  MultiResolutionRequest{CurrentValues: []string{"id-alpha"}, References: []xpv2.Reference{{Name: "alpha"}, {Name: "beta"}}},
			want: false,
		},
		"EqualLengthValuesCached": {
			req:  MultiResolutionRequest{CurrentValues: []string{"manual"}, References: []xpv2.Reference{{Name: "alpha"}}},
			want: true,
		},
		"ValuesWithoutReferencesCached": {
			req:  MultiResolutionRequest{CurrentValues: []string{"manual"}},
			want: true,
		},
		"NoValuesNoReferences": {
			req:  MultiResolutionRequest{},
			want: true,
		},
		"NoValuesResolvesAll": {
			req:  MultiResolutionRequest{References: []xpv2.Reference{{Name: "alpha"}, {Name: "beta"}}},
			want: false,
		},
		"AlwaysPolicyReResolves": {
			req:  MultiResolutionRequest{CurrentValues: []string{"id-alpha"}, References: []xpv2.Reference{alwaysRef}},
			want: false,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req := tc.req
			if got := req.IsNoOp(); got != tc.want {
				t.Errorf("IsNoOp(): want %t, got %t", tc.want, got)
			}
		})
	}
}

func TestNamespacedMultiResolutionRequestIsNoOp(t *testing.T) {
	alwaysPolicy := xpv2.ResolvePolicyAlways
	alwaysRef := xpv2.NamespacedReference{Name: "alpha", Policy: &xpv2.Policy{Resolve: &alwaysPolicy}}

	cases := map[string]struct {
		req  MultiNamespacedResolutionRequest
		want bool
	}{
		"ValuesShrink": {
			req:  MultiNamespacedResolutionRequest{CurrentValues: []string{"id-alpha", "id-beta"}, References: []xpv2.NamespacedReference{{Name: "alpha"}}},
			want: false,
		},
		"ValuesGrow": {
			req:  MultiNamespacedResolutionRequest{CurrentValues: []string{"id-alpha"}, References: []xpv2.NamespacedReference{{Name: "alpha"}, {Name: "beta"}}},
			want: false,
		},
		"EqualLengthValuesCached": {
			req:  MultiNamespacedResolutionRequest{CurrentValues: []string{"manual"}, References: []xpv2.NamespacedReference{{Name: "alpha"}}},
			want: true,
		},
		"ValuesWithoutReferencesCached": {
			req:  MultiNamespacedResolutionRequest{CurrentValues: []string{"manual"}},
			want: true,
		},
		"NoValuesNoReferences": {
			req:  MultiNamespacedResolutionRequest{},
			want: true,
		},
		"NoValuesResolvesAll": {
			req:  MultiNamespacedResolutionRequest{References: []xpv2.NamespacedReference{{Name: "alpha"}, {Name: "beta"}}},
			want: false,
		},
		"AlwaysPolicyReResolves": {
			req:  MultiNamespacedResolutionRequest{CurrentValues: []string{"id-alpha"}, References: []xpv2.NamespacedReference{alwaysRef}},
			want: false,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req := tc.req
			if got := req.IsNoOp(); got != tc.want {
				t.Errorf("IsNoOp(): want %t, got %t", tc.want, got)
			}
		})
	}
}

func TestAPIResolverResolveMultipleValueShapeChange(t *testing.T) {
	cases := map[string]struct {
		c    client.Reader
		from resource.Managed
		req  MultiResolutionRequest
		want MultiResolutionResponse
	}{
		"ShrinkRemovesValueOfDroppedReference": {
			c: &test.MockClient{MockGet: getAsExternalNameTarget},
			req: MultiResolutionRequest{
				CurrentValues: []string{"id-alpha", "id-beta"},
				References:    []xpv2.Reference{{Name: "alpha"}},
				To:            To{Managed: &fake.Managed{}},
				Extract:       ExternalName(),
			},
			want: MultiResolutionResponse{
				ResolvedValues:     []string{"id-alpha"},
				ResolvedReferences: []xpv2.Reference{{Name: "alpha"}},
			},
		},
		"GrowResolvesAllCurrentReferences": {
			c: &test.MockClient{MockGet: getAsExternalNameTarget},
			req: MultiResolutionRequest{
				CurrentValues: []string{"id-alpha"},
				References:    []xpv2.Reference{{Name: "alpha"}, {Name: "beta"}},
				To:            To{Managed: &fake.Managed{}},
				Extract:       ExternalName(),
			},
			want: MultiResolutionResponse{
				ResolvedValues:     []string{"id-alpha", "id-beta"},
				ResolvedReferences: []xpv2.Reference{{Name: "alpha"}, {Name: "beta"}},
			},
		},
		"EqualLengthValuesRemainCached": {
			c: neverGetClient(),
			req: MultiResolutionRequest{
				CurrentValues: []string{"manual"},
				References:    []xpv2.Reference{{Name: "alpha"}},
				To:            To{Managed: &fake.Managed{}},
				Extract:       ExternalName(),
			},
			want: MultiResolutionResponse{
				ResolvedValues:     []string{"manual"},
				ResolvedReferences: []xpv2.Reference{{Name: "alpha"}},
			},
		},
		"ValuesWithoutReferencesRemainCached": {
			c: neverGetClient(),
			req: MultiResolutionRequest{
				CurrentValues: []string{"manual"},
				To:            To{Managed: &fake.Managed{}},
				Extract:       ExternalName(),
			},
			want: MultiResolutionResponse{
				ResolvedValues: []string{"manual"},
			},
		},
		"EmptyValuesResolveAllReferences": {
			c: &test.MockClient{MockGet: getAsExternalNameTarget},
			req: MultiResolutionRequest{
				References: []xpv2.Reference{{Name: "alpha"}, {Name: "beta"}},
				To:         To{Managed: &fake.Managed{}},
				Extract:    ExternalName(),
			},
			want: MultiResolutionResponse{
				ResolvedValues:     []string{"id-alpha", "id-beta"},
				ResolvedReferences: []xpv2.Reference{{Name: "alpha"}, {Name: "beta"}},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := NewAPIResolver(tc.c, &fake.Managed{})

			got, err := r.ResolveMultiple(context.Background(), tc.req)
			if err != nil {
				t.Errorf("ResolveMultiple(): unexpected error: %v", err)

				return
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("\nResolveMultiple(): -want +got:\n%s", diff)
			}
		})
	}
}

func TestAPINamespacedResolverResolveMultipleValueShapeChange(t *testing.T) {
	from := &fake.Managed{ObjectMeta: metav1.ObjectMeta{Namespace: "team-a"}}

	cases := map[string]struct {
		c    client.Reader
		req  MultiNamespacedResolutionRequest
		want MultiNamespacedResolutionResponse
	}{
		"ShrinkRemovesValueOfDroppedReference": {
			c: &test.MockClient{MockGet: getAsExternalNameTarget},
			req: MultiNamespacedResolutionRequest{
				CurrentValues: []string{"id-alpha", "id-beta"},
				References:    []xpv2.NamespacedReference{{Name: "alpha"}},
				To:            To{Managed: &fake.Managed{}},
				Extract:       ExternalName(),
			},
			want: MultiNamespacedResolutionResponse{
				ResolvedValues:     []string{"id-alpha"},
				ResolvedReferences: []xpv2.NamespacedReference{{Name: "alpha"}},
			},
		},
		"GrowResolvesAllCurrentReferences": {
			c: &test.MockClient{MockGet: getAsExternalNameTarget},
			req: MultiNamespacedResolutionRequest{
				CurrentValues: []string{"id-alpha"},
				References:    []xpv2.NamespacedReference{{Name: "alpha"}, {Name: "beta"}},
				To:            To{Managed: &fake.Managed{}},
				Extract:       ExternalName(),
			},
			want: MultiNamespacedResolutionResponse{
				ResolvedValues:     []string{"id-alpha", "id-beta"},
				ResolvedReferences: []xpv2.NamespacedReference{{Name: "alpha"}, {Name: "beta"}},
			},
		},
		"EqualLengthValuesRemainCached": {
			c: neverGetClient(),
			req: MultiNamespacedResolutionRequest{
				CurrentValues: []string{"manual"},
				References:    []xpv2.NamespacedReference{{Name: "alpha"}},
				To:            To{Managed: &fake.Managed{}},
				Extract:       ExternalName(),
			},
			want: MultiNamespacedResolutionResponse{
				ResolvedValues:     []string{"manual"},
				ResolvedReferences: []xpv2.NamespacedReference{{Name: "alpha"}},
			},
		},
		"ValuesWithoutReferencesRemainCached": {
			c: neverGetClient(),
			req: MultiNamespacedResolutionRequest{
				CurrentValues: []string{"manual"},
				To:            To{Managed: &fake.Managed{}},
				Extract:       ExternalName(),
			},
			want: MultiNamespacedResolutionResponse{
				ResolvedValues: []string{"manual"},
			},
		},
		"EmptyValuesResolveAllReferences": {
			c: &test.MockClient{MockGet: getAsExternalNameTarget},
			req: MultiNamespacedResolutionRequest{
				References: []xpv2.NamespacedReference{{Name: "alpha"}, {Name: "beta"}},
				To:         To{Managed: &fake.Managed{}},
				Extract:    ExternalName(),
			},
			want: MultiNamespacedResolutionResponse{
				ResolvedValues:     []string{"id-alpha", "id-beta"},
				ResolvedReferences: []xpv2.NamespacedReference{{Name: "alpha"}, {Name: "beta"}},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := NewAPINamespacedResolver(tc.c, from)

			got, err := r.ResolveMultiple(context.Background(), tc.req)
			if err != nil {
				t.Errorf("ResolveMultiple(): unexpected error: %v", err)

				return
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("\nResolveMultiple(): -want +got:\n%s", diff)
			}
		})
	}
}
