/*
Copyright 2019 The Crossplane Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package managed

import (
	"context"
	"encoding/json"
	"testing"

	xpv2 "github.com/crossplane/crossplane/apis/v2/core/v2"
	"github.com/google/go-cmp/cmp"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/crossplane/crossplane-runtime/v2/pkg/errors"
	"github.com/crossplane/crossplane-runtime/v2/pkg/meta"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource"
	"github.com/crossplane/crossplane-runtime/v2/pkg/resource/fake"
	"github.com/crossplane/crossplane-runtime/v2/pkg/test"
)

var (
	_ Initializer              = &NameAsExternalName{}
	_ ConnectionPublisher      = &APISecretPublisher{}
	_ LocalConnectionPublisher = &APILocalSecretPublisher{}
)

func TestNameAsExternalName(t *testing.T) {
	type args struct {
		ctx context.Context
		mg  resource.Managed
	}

	type want struct {
		err error
		mg  resource.Managed
	}

	errBoom := errors.New("boom")
	testExternalName := "my-" +
		"external-name"

	cases := map[string]struct {
		client client.Client
		args   args
		want   want
	}{
		"UpdateManagedError": {
			client: &test.MockClient{MockUpdate: test.NewMockUpdateFn(errBoom)},
			args: args{
				ctx: context.Background(),
				mg:  &fake.LegacyManaged{ObjectMeta: metav1.ObjectMeta{Name: testExternalName}},
			},
			want: want{
				err: errors.Wrap(errBoom, errUpdateManaged),
				mg: &fake.LegacyManaged{ObjectMeta: metav1.ObjectMeta{
					Name:        testExternalName,
					Annotations: map[string]string{meta.AnnotationKeyExternalName: testExternalName},
				}},
			},
		},
		"UpdateSuccessful": {
			client: &test.MockClient{MockUpdate: test.NewMockUpdateFn(nil)},
			args: args{
				ctx: context.Background(),
				mg:  &fake.LegacyManaged{ObjectMeta: metav1.ObjectMeta{Name: testExternalName}},
			},
			want: want{
				err: nil,
				mg: &fake.LegacyManaged{ObjectMeta: metav1.ObjectMeta{
					Name:        testExternalName,
					Annotations: map[string]string{meta.AnnotationKeyExternalName: testExternalName},
				}},
			},
		},
		"UpdateNotNeeded": {
			args: args{
				ctx: context.Background(),
				mg: &fake.LegacyManaged{ObjectMeta: metav1.ObjectMeta{
					Name:        testExternalName,
					Annotations: map[string]string{meta.AnnotationKeyExternalName: "some-name"},
				}},
			},
			want: want{
				err: nil,
				mg: &fake.LegacyManaged{ObjectMeta: metav1.ObjectMeta{
					Name:        testExternalName,
					Annotations: map[string]string{meta.AnnotationKeyExternalName: "some-name"},
				}},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			api := NewNameAsExternalName(tc.client)

			err := api.Initialize(tc.args.ctx, tc.args.mg)
			if diff := cmp.Diff(tc.want.err, err, test.EquateErrors()); diff != "" {
				t.Errorf("api.Initialize(...): -want error, +got error:\n%s", diff)
			}

			if diff := cmp.Diff(tc.want.mg, tc.args.mg, test.EquateConditions()); diff != "" {
				t.Errorf("api.Initialize(...) Managed: -want, +got:\n%s", diff)
			}
		})
	}
}

func TestAPISecretPublisher(t *testing.T) {
	errBoom := errors.New("boom")

	mg := &fake.LegacyManaged{
		ConnectionSecretWriterTo: fake.ConnectionSecretWriterTo{Ref: &xpv2.SecretReference{
			Namespace: "coolnamespace",
			Name:      "coolsecret",
		}},
	}

	cd := ConnectionDetails{"cool": {42}}

	type fields struct {
		secret resource.Applicator
		typer  runtime.ObjectTyper
	}

	type args struct {
		ctx context.Context
		mg  resource.LegacyManaged
		c   ConnectionDetails
	}

	type want struct {
		err       error
		published bool
	}

	cases := map[string]struct {
		reason string
		fields fields
		args   args
		want   want
	}{
		"ResourceDoesNotPublishSecret": {
			reason: "A managed resource with a nil GetWriteConnectionSecretToReference should not publish a secret",
			args: args{
				ctx: context.Background(),
				mg:  &fake.LegacyManaged{},
			},
		},
		"ApplyError": {
			reason: "An error applying the connection secret should be returned",
			fields: fields{
				secret: resource.ApplyFn(func(_ context.Context, _ client.Object, _ ...resource.ApplyOption) error { return errBoom }),
				typer:  fake.SchemeWith(&fake.LegacyManaged{}),
			},
			args: args{
				ctx: context.Background(),
				mg:  mg,
			},
			want: want{
				err: errors.Wrap(errBoom, errCreateOrUpdateSecret),
			},
		},
		"AlreadyPublished": {
			reason: "An up to date connection secret should result in no error and not being published",
			fields: fields{
				secret: resource.ApplyFn(func(ctx context.Context, o client.Object, ao ...resource.ApplyOption) error {
					want := resource.ConnectionSecretFor(mg, fake.GVK(mg))

					want.Data = cd
					for _, fn := range ao {
						if err := fn(ctx, o, want); err != nil {
							return err
						}
					}

					return nil
				}),
				typer: fake.SchemeWith(&fake.LegacyManaged{}),
			},
			args: args{
				ctx: context.Background(),
				mg:  mg,
				c:   cd,
			},
			want: want{
				published: false,
				err:       nil,
			},
		},
		"Success": {
			reason: "A successful application of the connection secret should result in no error",
			fields: fields{
				secret: resource.ApplyFn(func(_ context.Context, o client.Object, _ ...resource.ApplyOption) error {
					want := resource.ConnectionSecretFor(mg, fake.GVK(mg))

					want.Data = cd
					if diff := cmp.Diff(want, o); diff != "" {
						t.Errorf("-want, +got:\n%s", diff)
					}

					return nil
				}),
				typer: fake.SchemeWith(&fake.LegacyManaged{}),
			},
			args: args{
				ctx: context.Background(),
				mg:  mg,
				c:   cd,
			},
			want: want{
				published: true,
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			a := &APISecretPublisher{tc.fields.secret, tc.fields.typer}

			got, gotErr := a.PublishConnection(tc.args.ctx, tc.args.mg, tc.args.c)
			if diff := cmp.Diff(tc.want.err, gotErr, test.EquateErrors()); diff != "" {
				t.Errorf("\n%s\nPublish(...): -wantErr, +gotErr:\n%s", tc.reason, diff)
			}

			if diff := cmp.Diff(tc.want.published, got); diff != "" {
				t.Errorf("\n%s\nPublish(...): -wantPublished, +gotPublished:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestAPILocalSecretPublisher(t *testing.T) {
	errBoom := errors.New("boom")

	mg := &fake.ModernManaged{
		LocalConnectionSecretWriterTo: fake.LocalConnectionSecretWriterTo{Ref: &xpv2.LocalSecretReference{
			Name: "coolsecret",
		}},
	}

	cd := ConnectionDetails{"cool": {42}}

	type fields struct {
		secret resource.Applicator
		typer  runtime.ObjectTyper
	}

	type args struct {
		ctx context.Context
		mg  resource.ModernManaged
		c   ConnectionDetails
	}

	type want struct {
		err       error
		published bool
	}

	cases := map[string]struct {
		reason string
		fields fields
		args   args
		want   want
	}{
		"ResourceDoesNotPublishSecret": {
			reason: "A managed resource with a nil GetWriteConnectionSecretToReference should not publish a secret",
			args: args{
				ctx: context.Background(),
				mg:  &fake.ModernManaged{},
			},
		},
		"ApplyError": {
			reason: "An error applying the connection secret should be returned",
			fields: fields{
				secret: resource.ApplyFn(func(_ context.Context, _ client.Object, _ ...resource.ApplyOption) error { return errBoom }),
				typer:  fake.SchemeWith(&fake.ModernManaged{}),
			},
			args: args{
				ctx: context.Background(),
				mg:  mg,
			},
			want: want{
				err: errors.Wrap(errBoom, errCreateOrUpdateSecret),
			},
		},
		"AlreadyPublished": {
			reason: "An up to date connection secret should result in no error and not being published",
			fields: fields{
				secret: resource.ApplyFn(func(ctx context.Context, o client.Object, ao ...resource.ApplyOption) error {
					want := resource.LocalConnectionSecretFor(mg, fake.GVK(mg))

					want.Data = cd
					for _, fn := range ao {
						if err := fn(ctx, o, want); err != nil {
							return err
						}
					}

					return nil
				}),
				typer: fake.SchemeWith(&fake.ModernManaged{}),
			},
			args: args{
				ctx: context.Background(),
				mg:  mg,
				c:   cd,
			},
			want: want{
				published: false,
				err:       nil,
			},
		},
		"Success": {
			reason: "A successful application of the connection secret should result in no error",
			fields: fields{
				secret: resource.ApplyFn(func(_ context.Context, o client.Object, _ ...resource.ApplyOption) error {
					want := resource.LocalConnectionSecretFor(mg, fake.GVK(mg))

					want.Data = cd
					if diff := cmp.Diff(want, o); diff != "" {
						t.Errorf("-want, +got:\n%s", diff)
					}

					return nil
				}),
				typer: fake.SchemeWith(&fake.ModernManaged{}),
			},
			args: args{
				ctx: context.Background(),
				mg:  mg,
				c:   cd,
			},
			want: want{
				published: true,
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			a := &APILocalSecretPublisher{tc.fields.secret, tc.fields.typer}

			got, gotErr := a.PublishConnection(tc.args.ctx, tc.args.mg, tc.args.c)
			if diff := cmp.Diff(tc.want.err, gotErr, test.EquateErrors()); diff != "" {
				t.Errorf("\n%s\nPublish(...): -wantErr, +gotErr:\n%s", tc.reason, diff)
			}

			if diff := cmp.Diff(tc.want.published, got); diff != "" {
				t.Errorf("\n%s\nPublish(...): -wantPublished, +gotPublished:\n%s", tc.reason, diff)
			}
		})
	}
}

type mockSimpleReferencer struct {
	resource.Managed

	MockResolveReferences func(context.Context, client.Reader) error `json:"-"`
}

func (r *mockSimpleReferencer) ResolveReferences(ctx context.Context, c client.Reader) error {
	return r.MockResolveReferences(ctx, c)
}

func (r *mockSimpleReferencer) DeepCopyObject() runtime.Object {
	return &mockSimpleReferencer{Managed: r.Managed.DeepCopyObject().(resource.Managed)}
}

func (r *mockSimpleReferencer) Equal(s *mockSimpleReferencer) bool {
	return cmp.Equal(r.Managed, s.Managed)
}

// optionalRefValueManaged mimics the shape of generated types with a
// resolvable string field, whose generated ResolveReferences rewrites the
// field through reference.ToPtrValue.
type optionalRefValueManaged struct {
	fake.Managed

	Spec                  optionalRefValueSpec                       `json:"spec,omitzero"`
	MockResolveReferences func(context.Context, client.Reader) error `json:"-"`
}

type optionalRefValueSpec struct {
	ForProvider optionalRefValueParams `json:"forProvider,omitzero"`
}

type optionalRefValueParams struct {
	Value *string `json:"value,omitempty"`
}

func (m *optionalRefValueManaged) ResolveReferences(ctx context.Context, c client.Reader) error {
	return m.MockResolveReferences(ctx, c)
}

//nolint:musttag // We only use JSON to round-trip convert this mock.
func (m *optionalRefValueManaged) DeepCopyObject() runtime.Object {
	out := &optionalRefValueManaged{}

	j, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}

	_ = json.Unmarshal(j, out)

	return out
}

func TestDropNulls(t *testing.T) {
	cases := map[string]struct {
		patch string
		want  string
	}{
		"RemovalOnlyPatchIsDropped": {
			patch: `{"apiVersion":"g/v1","kind":"K","spec":{"forProvider":{"value":null}}}`,
			want:  "",
		},
		"NullsDroppedValuesKept": {
			patch: `{"apiVersion":"g/v1","kind":"K","spec":{"forProvider":{"value":null,"other":"x"}}}`,
			want:  `{"apiVersion":"g/v1","kind":"K","spec":{"forProvider":{"other":"x"}}}`,
		},
		"NoNullsUntouched": {
			patch: `{"apiVersion":"g/v1","kind":"K","spec":{"forProvider":{"value":"x"}}}`,
			want:  `{"apiVersion":"g/v1","kind":"K","spec":{"forProvider":{"value":"x"}}}`,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := dropNulls([]byte(tc.patch))
			if err != nil {
				t.Fatalf("dropNulls(...): unexpected error: %v", err)
			}

			if diff := cmp.Diff(tc.want, string(got)); diff != "" {
				t.Errorf("\ndropNulls(...): -want, +got:\n%s", diff)
			}
		})
	}
}

func TestNilEmptyStringEqual(t *testing.T) {
	empty := ""
	x := "x"

	cases := map[string]struct {
		a, b *optionalRefValueParams
		want bool
	}{
		"NilAndEmptyAreEqual": {
			a:    &optionalRefValueParams{},
			b:    &optionalRefValueParams{Value: &empty},
			want: true,
		},
		"DifferentValuesAreNotEqual": {
			a:    &optionalRefValueParams{Value: &empty},
			b:    &optionalRefValueParams{Value: &x},
			want: false,
		},
		"NilAndValueAreNotEqual": {
			a:    &optionalRefValueParams{},
			b:    &optionalRefValueParams{Value: &x},
			want: false,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := cmp.Equal(tc.a, tc.b, nilEmptyStringEqual); got != tc.want {
				t.Errorf("cmp.Equal(...): -want, +got: %v != %v", tc.want, got)
			}
		})
	}
}

func TestResolveReferencesPointerRewrites(t *testing.T) {
	empty := ""
	resolved := "resolved"
	stale := "stale"

	cases := map[string]struct {
		reason    string
		value     *string
		resolve   func(m *optionalRefValueManaged)
		wantPatch string
	}{
		"PinnedEmptyStringIsStable": {
			reason: "A resolution that rewrites a pinned empty string to nil must not be patched, because the merge patch would carry a null that the API server rejects for a typed field.",
			value:  &empty,
			resolve: func(m *optionalRefValueManaged) {
				m.Spec.ForProvider.Value = nil
			},
			wantPatch: "",
		},
		"ResolutionStillApplies": {
			reason: "A resolution that resolves a value must still be patched.",
			resolve: func(m *optionalRefValueManaged) {
				m.Spec.ForProvider.Value = &resolved
			},
			wantPatch: `{"spec":{"forProvider":{"value":"resolved"}}}`,
		},
		"StaleValueRemovalIsSkipped": {
			reason: "A resolution that clears a stale value to nil must not be patched, because the merge patch would carry a null that the API server rejects for a typed field.",
			value:  &stale,
			resolve: func(m *optionalRefValueManaged) {
				m.Spec.ForProvider.Value = nil
			},
			wantPatch: "",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var patchData []byte

			c := &test.MockClient{
				MockPatch: func(_ context.Context, _ client.Object, p client.Patch, _ ...client.PatchOption) error {
					var err error
					patchData, err = p.Data(nil)
					return err
				},
			}

			mg := &optionalRefValueManaged{
				Spec: optionalRefValueSpec{ForProvider: optionalRefValueParams{Value: tc.value}},
			}
			mg.MockResolveReferences = func(_ context.Context, _ client.Reader) error {
				tc.resolve(mg)
				return nil
			}

			if err := NewAPISimpleReferenceResolver(c).ResolveReferences(context.Background(), mg); err != nil {
				t.Fatalf("ResolveReferences(...): unexpected error: %v", err)
			}

			if diff := cmp.Diff(tc.wantPatch, string(patchData)); diff != "" {
				t.Errorf("\nResolveReferences(...): -wantPatch, +gotPatch:\n%s", diff)
			}
		})
	}
}

// twoRefValueManaged mimics the shape of generated types whose resolver writes
// more than one field, e.g. a managed resource resolving both a user id and a
// list of role ids.
type twoRefValueManaged struct {
	fake.Managed

	Spec                  twoRefValueSpec                            `json:"spec,omitzero"`
	MockResolveReferences func(context.Context, client.Reader) error `json:"-"`
}

type twoRefValueSpec struct {
	ForProvider twoRefValueParams `json:"forProvider,omitzero"`
}

type twoRefValueParams struct {
	UserID *string  `json:"userId,omitempty"`
	Roles  []string `json:"roles,omitempty"`
}

func (m *twoRefValueManaged) ResolveReferences(ctx context.Context, c client.Reader) error {
	return m.MockResolveReferences(ctx, c)
}

//nolint:musttag // We only use JSON to round-trip convert this mock.
func (m *twoRefValueManaged) DeepCopyObject() runtime.Object {
	out := &twoRefValueManaged{}

	j, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}

	_ = json.Unmarshal(j, out)

	return out
}

// TestResolveReferencesLeavesUntouchedFieldsAlone pins the patch type reference
// resolution writes with. The prepared patch carries only the fields the
// resolution changed, so writing it as an apply patch would replace the whole
// field set of the resolver's field owner and delete every field an earlier pass
// wrote that this one omits. A merge patch leaves those fields alone.
func TestResolveReferencesLeavesUntouchedFieldsAlone(t *testing.T) {
	userID := "auth0|user"

	var (
		gotType types.PatchType
		gotData []byte
	)

	c := &test.MockClient{
		MockPatch: func(_ context.Context, _ client.Object, p client.Patch, _ ...client.PatchOption) error {
			var err error
			gotType = p.Type()
			gotData, err = p.Data(nil)

			return err
		},
	}

	mg := &twoRefValueManaged{
		Spec: twoRefValueSpec{ForProvider: twoRefValueParams{
			UserID: &userID,
			Roles:  []string{"rol-a", "rol-b"},
		}},
	}
	mg.MockResolveReferences = func(_ context.Context, _ client.Reader) error {
		// The reference list shrank, so only the resolved list changes.
		mg.Spec.ForProvider.Roles = []string{"rol-a"}

		return nil
	}

	if err := NewAPISimpleReferenceResolver(c).ResolveReferences(context.Background(), mg); err != nil {
		t.Fatalf("ResolveReferences(...): unexpected error: %v", err)
	}

	if gotType != types.MergePatchType {
		t.Errorf("ResolveReferences(...): want patch type %q, got %q", types.MergePatchType, gotType)
	}

	const wantPatch = `{"spec":{"forProvider":{"roles":["rol-a"]}}}`
	if diff := cmp.Diff(wantPatch, string(gotData)); diff != "" {
		t.Errorf("\nResolveReferences(...): -wantPatch, +gotPatch:\n%s", diff)
	}
}

func TestResolveReferences(t *testing.T) {
	errBoom := errors.New("boom")

	different := &fake.LegacyManaged{}

	type args struct {
		ctx context.Context
		mg  resource.Managed
	}

	cases := map[string]struct {
		reason string
		c      client.Client
		args   args
		want   error
	}{
		"NoReferencersFound": {
			reason: "Should return early without error when the managed resource has no references.",
			args: args{
				ctx: context.Background(),
				mg:  &fake.LegacyManaged{},
			},
			want: nil,
		},
		"ResolveReferencesError": {
			reason: "Should return errors encountered while resolving references.",
			c: &test.MockClient{
				MockUpdate: test.NewMockUpdateFn(nil),
			},
			args: args{
				ctx: context.Background(),
				mg: &mockSimpleReferencer{
					Managed: &fake.LegacyManaged{},
					MockResolveReferences: func(context.Context, client.Reader) error {
						return errBoom
					},
				},
			},
			want: errors.Wrap(errBoom, errResolveReferences),
		},
		"SuccessfulNoop": {
			reason: "Should return without error when resolution does not change the managed resource.",
			c: &test.MockClient{
				MockUpdate: test.NewMockUpdateFn(nil),
			},
			args: args{
				ctx: context.Background(),
				mg: &mockSimpleReferencer{
					Managed: &fake.LegacyManaged{},
					MockResolveReferences: func(context.Context, client.Reader) error {
						return nil
					},
				},
			},
			want: nil,
		},
		"SuccessfulUpdate": {
			reason: "Should return without error when a value is successfully resolved.",
			c: &test.MockClient{
				MockPatch: test.NewMockPatchFn(nil),
			},
			args: args{
				ctx: context.Background(),
				mg: &mockSimpleReferencer{
					Managed: different,
					MockResolveReferences: func(context.Context, client.Reader) error {
						different.SetName("I'm different!")
						return nil
					},
				},
			},
			want: nil,
		},
		"PatchError": {
			reason: "Should return an error when the managed resource cannot be updated.",
			c: &test.MockClient{
				MockPatch: test.NewMockPatchFn(errBoom),
			},
			args: args{
				ctx: context.Background(),
				mg: &mockSimpleReferencer{
					Managed: different,
					MockResolveReferences: func(context.Context, client.Reader) error {
						different.SetName("I'm different-er!")
						return nil
					},
				},
			},
			want: errors.Wrap(errBoom, errPatchManaged),
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r := NewAPISimpleReferenceResolver(tc.c)

			got := r.ResolveReferences(tc.args.ctx, tc.args.mg)
			if diff := cmp.Diff(tc.want, got, test.EquateErrors()); diff != "" {
				t.Errorf("\n%s\nr.ResolveReferences(...): -want, +got:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestPrepareJSONMerge(t *testing.T) {
	type args struct {
		existing runtime.Object
		resolved runtime.Object
	}

	type want struct {
		patch string
		err   error
	}

	cases := map[string]struct {
		reason string
		args   args
		want   want
	}{
		"SuccessfulPatch": {
			reason: "Should successfully compute the JSON merge patch document.",
			args: args{
				existing: &fake.LegacyManaged{},
				resolved: &fake.LegacyManaged{
					ObjectMeta: metav1.ObjectMeta{
						Name: "resolved",
					},
				},
			},
			want: want{
				patch: `{"name":"resolved"}`,
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			patch, err := prepareJSONMerge(tc.args.existing, tc.args.resolved)
			if diff := cmp.Diff(tc.want.err, err, test.EquateErrors()); diff != "" {
				t.Errorf("\n%s\nprepareJSONMerge(...): -wantErr, +gotErr:\n%s", tc.reason, diff)
			}

			if diff := cmp.Diff(tc.want.patch, string(patch)); diff != "" {
				t.Errorf("\n%s\nprepareJSONMerge(...): -want, +got:\n%s", tc.reason, diff)
			}
		})
	}
}

func TestRetryingCriticalAnnotationUpdater(t *testing.T) {
	errBoom := errors.New("boom")

	type args struct {
		ctx context.Context
		o   client.Object
	}

	type want struct {
		err error
		o   client.Object
	}

	setLabels := func(obj client.Object) error {
		obj.SetLabels(map[string]string{"getcalled": "true"})
		return nil
	}
	objectReturnedByGet := &fake.LegacyManaged{}
	setLabels(objectReturnedByGet)

	cases := map[string]struct {
		reason string
		c      *test.MockClient
		args   args
		want   want
	}{
		"UpdateConflictGetError": {
			reason: "We should return any error we encounter getting the supplied object",
			c: &test.MockClient{
				MockGet: test.NewMockGetFn(errBoom, setLabels),
				MockUpdate: test.NewMockUpdateFn(kerrors.NewConflict(schema.GroupResource{
					Group:    "foo.com",
					Resource: "bars",
				}, "abc", errBoom)),
			},
			args: args{
				o: &fake.LegacyManaged{},
			},
			want: want{
				err: errors.Wrap(errBoom, errUpdateCriticalAnnotations),
				o:   objectReturnedByGet,
			},
		},
		"UpdateError": {
			reason: "We should return any error we encounter updating the supplied object",
			c: &test.MockClient{
				MockGet:    test.NewMockGetFn(nil, setLabels),
				MockUpdate: test.NewMockUpdateFn(errBoom),
			},
			args: args{
				o: &fake.LegacyManaged{},
			},
			want: want{
				err: errors.Wrap(errBoom, errUpdateCriticalAnnotations),
				o:   &fake.LegacyManaged{},
			},
		},
		"SuccessfulGetAfterAConflict": {
			reason: "A successful get after a conflict should not hide the conflict error and prevent retries",
			c: &test.MockClient{
				MockGet: test.NewMockGetFn(nil, setLabels),
				MockUpdate: test.NewMockUpdateFn(kerrors.NewConflict(schema.GroupResource{
					Group:    "foo.com",
					Resource: "bars",
				}, "abc", errBoom)),
			},
			args: args{
				o: &fake.LegacyManaged{},
			},
			want: want{
				err: errors.Wrap(kerrors.NewConflict(schema.GroupResource{
					Group:    "foo.com",
					Resource: "bars",
				}, "abc", errBoom), errUpdateCriticalAnnotations),
				o: objectReturnedByGet,
			},
		},
		"Success": {
			reason: "We should return without error if we successfully update our annotations",
			c: &test.MockClient{
				MockGet:    test.NewMockGetFn(nil, setLabels),
				MockUpdate: test.NewMockUpdateFn(errBoom),
			},
			args: args{
				o: &fake.LegacyManaged{},
			},
			want: want{
				err: errors.Wrap(errBoom, errUpdateCriticalAnnotations),
				o:   &fake.LegacyManaged{},
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			u := NewRetryingCriticalAnnotationUpdater(tc.c)

			got := u.UpdateCriticalAnnotations(tc.args.ctx, tc.args.o)
			if diff := cmp.Diff(tc.want.err, got, test.EquateErrors()); diff != "" {
				t.Errorf("\n%s\nu.UpdateCriticalAnnotations(...): -want, +got:\n%s", tc.reason, diff)
			}

			if diff := cmp.Diff(tc.want.o, tc.args.o); diff != "" {
				t.Errorf("\n%s\nu.UpdateCriticalAnnotations(...): -want, +got:\n%s", tc.reason, diff)
			}
		})
	}
}
