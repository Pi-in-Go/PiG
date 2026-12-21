package secrets

import (
	"context"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

var (
	secretTokenSchema = contracts.Str(contracts.Min(1), contracts.Max(200))
	secretBytesSchema = contracts.Bytes(contracts.Max(MaxSecretValueBytes))
	revisionSchema    = contracts.Str(contracts.Min(1), contracts.Max(200))
	secretWriteSchema = contracts.Obj(
		contracts.Prop("token", secretTokenSchema),
		contracts.Prop("revision", revisionSchema),
	)
)

// Secrets is the server-only local contract `p4.secrets.secrets` v2 (untraced).
// `thing` is the ordinary Thing whose lifecycle controls the secret.
// Upstream: apps/p4/plugins/secrets/contract.server.ts:26-48.
var Secrets = mustLocalContract(
	PluginID("secrets"),
	contracts.LocalDeclaration{
		Version: 2,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("put", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("thing", contracts.Str()),
					contracts.Prop("value", secretBytesSchema),
				),
				secretWriteSchema,
			)),
			contracts.Mem("get", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("thing", contracts.Str()),
					contracts.Prop("token", secretTokenSchema),
				),
				contracts.Obj(
					contracts.Prop("value", secretBytesSchema),
					contracts.Prop("revision", revisionSchema),
				),
			)),
			contracts.Mem("replace", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("thing", contracts.Str()),
					contracts.Prop("token", secretTokenSchema),
					contracts.Prop("value", secretBytesSchema),
					contracts.Prop("expectedRevision", contracts.Opt(revisionSchema)),
				),
				revisionSchema,
			)),
			contracts.Mem("remove", contracts.NewMethod(
				contracts.Obj(
					contracts.Prop("thing", contracts.Str()),
					contracts.Prop("token", secretTokenSchema),
				),
			)),
		},
	},
)

// FileVaultProvisioner is the local contract `p4.secrets.file-provisioner` v1
// called from FileVaultKind's making hook.
// Upstream: apps/p4/plugins/secrets/server.ts:45-49.
var FileVaultProvisioner = mustLocalContract(
	PluginID("file-provisioner"),
	contracts.LocalDeclaration{
		Version: 1,
		Params:  contracts.Params{},
		Members: []contracts.LocalEntry{
			contracts.Mem("provision", contracts.NewMethod(
				contracts.Obj(contracts.Prop("vault", contracts.Str())),
			)),
		},
	},
)

// SecretGetter is the subset of a Secrets client needed by WithSecret.
type SecretGetter interface {
	Get(ctx context.Context, thing ThingID, token string) (value []byte, revision string, err error)
}

// WithSecret temporarily provides secret bytes to use, then zeroes the
// provided slice whether use succeeds or returns an error.
// Upstream: apps/p4/plugins/secrets/contract.server.ts:51-63.
func WithSecret[T any](
	ctx context.Context,
	secrets SecretGetter,
	thing ThingID,
	token string,
	use func(value []byte, revision string) (T, error),
) (T, error) {
	var zero T
	value, revision, err := secrets.Get(ctx, thing, token)
	if err != nil {
		return zero, err
	}
	defer ZeroBytes(value)
	return use(value, revision)
}

// SecretsClient wraps a Chord *host.Reference to the Secrets contract with
// typed Go helpers.
type SecretsClient struct {
	ref *host.Reference
}

// NewSecretsClient wraps a *host.Reference obtained from host.Get(ctx, Secrets, ...).
func NewSecretsClient(ref *host.Reference) *SecretsClient {
	return &SecretsClient{ref: ref}
}

// Ref returns the underlying Chord reference.
func (c *SecretsClient) Ref() *host.Reference { return c.ref }

// Release releases the underlying Chord reference.
func (c *SecretsClient) Release() {
	if c != nil && c.ref != nil {
		c.ref.Release()
	}
}

// Put stores value for thing in the fixed file vault and returns its opaque
// token and initial revision.
func (c *SecretsClient) Put(ctx context.Context, thing ThingID, value []byte) (token, revision string, err error) {
	res, err := c.ref.Call("put", delta.JsonObjectOf("thing", thing, "value", value), ctx)
	if err != nil {
		return "", "", err
	}
	obj := res.(*delta.JsonObject)
	return jsonString(obj, "token"), jsonString(obj, "revision"), nil
}

// Get returns a fresh copy of the bytes and current revision when token is
// bound to thing. The caller should zero the returned slice when done (or use
// WithSecret).
func (c *SecretsClient) Get(ctx context.Context, thing ThingID, token string) (value []byte, revision string, err error) {
	res, err := c.ref.Call("get", delta.JsonObjectOf("thing", thing, "token", token), ctx)
	if err != nil {
		return nil, "", err
	}
	obj := res.(*delta.JsonObject)
	val, _ := obj.Value("value").([]byte)
	return val, jsonString(obj, "revision"), nil
}

// Replace replaces the bytes for (thing, token) without moving their vault
// binding and returns the new revision. If expectedRevision is non-nil, the
// replacement fails with ErrChanged when the current revision differs.
func (c *SecretsClient) Replace(ctx context.Context, thing ThingID, token string, value []byte, expectedRevision *string) (string, error) {
	args := delta.JsonObjectOf("thing", thing, "token", token, "value", value)
	if expectedRevision != nil {
		args.Set("expectedRevision", *expectedRevision)
	}
	res, err := c.ref.Call("replace", args, ctx)
	if err != nil {
		return "", err
	}
	rev, _ := res.(string)
	return rev, nil
}

// Remove deletes the value and its binding without a key lookup; safe to repeat.
func (c *SecretsClient) Remove(ctx context.Context, thing ThingID, token string) error {
	_, err := c.ref.Call("remove", delta.JsonObjectOf("thing", thing, "token", token), ctx)
	return err
}
