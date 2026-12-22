package secrets

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/Pi-in-Go/PiG/chord/delta"
	"github.com/Pi-in-Go/PiG/chord/next/contracts"
	"github.com/Pi-in-Go/PiG/chord/next/host"
)

const (
	putAttempts  = 4
	cleanupPage  = 50
	recoveryPage = 50
)

// ServerFacetOptions configures ServeServerFacet.
type ServerFacetOptions struct {
	// DataDir resolves the current Pi data directory.
	DataDir func() string
	// FileVaultID resolves the fixed file-vault Thing ID (e.g. from OneThing
	// for FileVaultKind). Returning "" causes Secrets.put to fail with
	// `p4.secrets.vault-failed`, matching upstream server.ts:153.
	FileVaultID func() ThingID
	// Custodian overrides the key custodian (defaults to NewFileVaultCustodian(DataDir)).
	Custodian KeyCustodian
}

// boundValue is the shared association tuple between Things records and
// EncryptedValueStore rows.
type boundValue struct {
	tokenHash string
	thing     ThingID
	vault     ThingID
	reference string
}

func (b boundValue) toJSON() *delta.JsonObject {
	return delta.JsonObjectOf(
		"reference", b.reference,
		"tokenHash", b.tokenHash,
		"thing", b.thing,
		"vault", b.vault,
	)
}

// ServeServerFacet registers the secrets plugin's server-side contracts on host:
//   - EncryptedValueStore (`p4.secrets.encrypted-value-store` v2, untraced)
//   - FileVaultProvisioner (`p4.secrets.file-provisioner` v1)
//   - ThingSecrets (`p4.things.secrets` v4, proxying SecretRecords + retire)
//   - Secrets (`p4.secrets.secrets` v2, untraced, with startup writer fencing & recovery)
//
// Upstream: apps/p4/plugins/secrets/server.ts:51-137.
func ServeServerFacet(h host.FacetHost, opts ServerFacetOptions) error {
	if err := ServeEncryptedValueStore(h); err != nil {
		return err
	}
	if err := serveFileVaultProvisioner(h, opts); err != nil {
		return err
	}
	if err := serveThingSecrets(h); err != nil {
		return err
	}
	return serveSecrets(h, opts)
}

func serveFileVaultProvisioner(h host.FacetHost, opts ServerFacetOptions) error {
	return h.Serve(
		FileVaultProvisioner,
		host.LocalFactory(func(_ *delta.JsonObject, _ host.Self) (contracts.MembersImplementation, error) {
			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"provision": func(args delta.JsonValue, _ context.Context) (delta.JsonValue, error) {
						vault := jsonString(args.(*delta.JsonObject), "vault")
						if opts.DataDir == nil {
							return nil, SecretError(ErrVaultFailed)
						}
						if err := ProvisionFileVaultKey(opts.DataDir(), vault); err != nil {
							return nil, err
						}
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveThingSecrets(h host.FacetHost) error {
	return h.Serve(
		ThingSecrets,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			records := self.Get(SecretRecords, delta.NewJsonObject(0))
			values := self.Get(EncryptedValueStore, delta.NewJsonObject(0))

			proxy := func(method string) contracts.MethodFunction {
				return func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
					return records.Call(method, args, ctx)
				}
			}

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"beginWrites":   proxy("beginWrites"),
					"checkOwner":    proxy("checkOwner"),
					"reserve":       proxy("reserve"),
					"commit":        proxy("commit"),
					"claimPending":  proxy("claimPending"),
					"settlePending": proxy("settlePending"),
					"cancelPending": proxy("cancelPending"),
					"isBound":       proxy("isBound"),
					"remove":        proxy("remove"),
					"retire": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						thing := jsonString(args.(*delta.JsonObject), "thing")
						if err := retireThingSecrets(ctx, records, values, thing); err != nil {
							return nil, err
						}
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{},
	)
}

func serveSecrets(h host.FacetHost, opts ServerFacetOptions) error {
	return h.Serve(
		Secrets,
		host.LocalFactory(func(_ *delta.JsonObject, self host.Self) (contracts.MembersImplementation, error) {
			records := self.Get(SecretRecords, delta.NewJsonObject(0))
			things := self.Get(ThingSecrets, delta.NewJsonObject(0))
			values := self.Get(EncryptedValueStore, delta.NewJsonObject(0))
			custodian := opts.Custodian
			if custodian == nil {
				custodian = NewFileVaultCustodian(opts.DataDir)
			}
			fileVault := opts.FileVaultID
			if fileVault == nil {
				fileVault = func() ThingID { return "" }
			}
			writer := uuid.NewString()

			// Fence older writers and clean up pending/orphaned writes before Secrets goes live.
			// Upstream: apps/p4/plugins/secrets/server.ts:98-101.
			self.Open(
				func(ctx context.Context) (any, error) {
					if err := activateWrites(ctx, things, values, writer); err != nil {
						return nil, err
					}
					return struct{}{}, nil
				},
				func(_ any, _ host.NativeCloseReason, _ context.Context) error {
					return nil
				},
			)

			return contracts.MembersImplementation{
				Methods: map[string]contracts.MethodFunction{
					"put": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						thing := jsonString(obj, "thing")
						val, _ := obj.Value("value").([]byte)
						token, rev, err := secretsPut(ctx, things, values, custodian, fileVault, writer, thing, val)
						if err != nil {
							return nil, err
						}
						return delta.JsonObjectOf("token", token, "revision", rev), nil
					},
					"get": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						thing := jsonString(obj, "thing")
						token := jsonString(obj, "token")
						binding, err := requiredBinding(ctx, records, thing, token)
						if err != nil {
							return nil, err
						}
						row, err := requiredRow(ctx, values, binding)
						if err != nil {
							return nil, err
						}
						plain, err := vaultCall(func() ([]byte, error) {
							key, err := custodian.KeyByReference(ctx, binding.vault, row.KeyReference)
							if err != nil {
								return nil, err
							}
							return withKey(key, func(k []byte) ([]byte, error) {
								if err := ctx.Err(); err != nil {
									return nil, err
								}
								return Decrypt(row, k)
							})
						})
						if err != nil {
							return nil, err
						}
						return delta.JsonObjectOf("value", plain, "revision", row.Revision), nil
					},
					"replace": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						thing := jsonString(obj, "thing")
						token := jsonString(obj, "token")
						val, _ := obj.Value("value").([]byte)
						expVal, hasExpected := obj.Get("expectedRevision")
						expectedRevision, _ := expVal.(string)

						binding, err := requiredBinding(ctx, records, thing, token)
						if err != nil {
							return nil, err
						}
						before, err := requiredRow(ctx, values, binding)
						if err != nil {
							return nil, err
						}
						if hasExpected && before.Revision != expectedRevision {
							return nil, SecretError(ErrChanged)
						}
						revision := uuid.NewString()
						rowObj, err := encryptForVault(ctx, custodian, binding, revision, val)
						if err != nil {
							return nil, err
						}
						replaceArgs := delta.JsonObjectOf("row", rowObj)
						if hasExpected {
							replaceArgs.Set("expectedRevision", expectedRevision)
						}
						if _, err := values.Call("replace", replaceArgs, ctx); err != nil {
							return nil, err
						}
						return revision, nil
					},
					"remove": func(args delta.JsonValue, ctx context.Context) (delta.JsonValue, error) {
						obj := args.(*delta.JsonObject)
						thing := jsonString(obj, "thing")
						token := jsonString(obj, "token")
						binding, found, err := bindingByHash(ctx, records, thing, HashToken(token))
						if err != nil {
							return nil, err
						}
						if found {
							if err := removeValue(ctx, things, values, binding); err != nil {
								return nil, err
							}
						}
						return nil, nil
					},
				},
			}, nil
		}),
		host.ServeOptions{Untraced: true},
	)
}

// secretsPut implements two-phase reserve/insert/commit with up to 4 collision
// retries and crash-safe abandonment.
// Upstream: apps/p4/plugins/secrets/server.ts:140-212.
func secretsPut(
	ctx context.Context,
	things *host.Reference,
	values *host.Reference,
	custodian KeyCustodian,
	fileVault func() ThingID,
	writer string,
	thing ThingID,
	value []byte,
) (string, string, error) {
	bg := context.Background()
	for range putAttempts {
		if _, err := things.Call("checkOwner", delta.JsonObjectOf("thing", thing), ctx); err != nil {
			return "", "", err
		}
		vault := fileVault()
		if vault == "" {
			return "", "", SecretError(ErrVaultFailed)
		}
		token, err := NewToken(32)
		if err != nil {
			return "", "", SecretError(ErrVaultFailed)
		}
		tokenHash := HashToken(token)
		reference := uuid.NewString()
		revision := uuid.NewString()
		pending := delta.JsonObjectOf(
			"writer", writer,
			"thing", thing,
			"tokenHash", tokenHash,
			"reference", reference,
			"vault", vault,
			"revision", revision,
		)
		cancel := func() {
			_, _ = things.Call("cancelPending", pending, bg)
		}

		resRaw, err := things.Call("reserve", pending, ctx)
		if err != nil {
			cancel()
			return "", "", err
		}
		resKind := jsonString(resRaw.(*delta.JsonObject), "kind")
		if resKind != "reserved" {
			cancel()
			if resKind == "collision" {
				continue
			}
			return "", "", SecretError(ErrVaultFailed)
		}

		discard := func() {
			_, _ = values.Call("discard", delta.JsonObjectOf("reference", reference, "revision", revision), bg)
		}
		abandon := func() {
			discard()
			cancel()
		}

		binding := boundValue{tokenHash: tokenHash, thing: thing, vault: vault, reference: reference}
		rowObj, err := encryptForVault(ctx, custodian, binding, revision, value)
		if err != nil {
			abandon()
			return "", "", err
		}

		insRaw, err := values.Call("insert", delta.JsonObjectOf("writer", writer, "row", rowObj), ctx)
		if err != nil {
			abandon()
			return "", "", err
		}
		insKind := jsonString(insRaw.(*delta.JsonObject), "kind")
		if insKind != "inserted" {
			cancel()
			if insKind == "collision" {
				continue
			}
			return "", "", SecretError(ErrVaultFailed)
		}

		commitRaw, err := things.Call("commit", pending, ctx)
		if err != nil {
			// A cancelled delivery may hide a commit. Keep ciphertext if isBound
			// reports bound or if the read-behind itself fails.
			boundRaw, checkErr := things.Call("isBound", delta.JsonObjectOf(
				"thing", thing,
				"tokenHash", tokenHash,
				"reference", reference,
				"vault", vault,
			), bg)
			if checkErr == nil {
				if bound, ok := boundRaw.(bool); ok && !bound {
					abandon()
				}
			}
			return "", "", err
		}
		if jsonString(commitRaw.(*delta.JsonObject), "kind") == "committed" {
			return token, revision, nil
		}
		abandon()
	}
	return "", "", SecretError(ErrVaultFailed)
}

// activateWrites fences older writers, then removes every pending write and
// sweeps unreferenced encrypted rows before Secrets goes live.
// Upstream: apps/p4/plugins/secrets/server.ts:215-241.
func activateWrites(ctx context.Context, things, values *host.Reference, writer string) error {
	// Fence ciphertext insertion first: an older object cannot write after recovery finds no row to discard.
	if _, err := values.Call("beginWrites", delta.JsonObjectOf("writer", writer), ctx); err != nil {
		return err
	}
	if _, err := things.Call("beginWrites", delta.JsonObjectOf("writer", writer), ctx); err != nil {
		return err
	}
	for {
		pendingRaw, err := things.Call("claimPending", delta.JsonObjectOf("writer", writer), ctx)
		if err != nil {
			return err
		}
		if pendingRaw == nil {
			break
		}
		pending := pendingRaw.(*delta.JsonObject)
		if _, err := values.Call("discard", delta.JsonObjectOf(
			"reference", jsonString(pending, "reference"),
			"revision", jsonString(pending, "revision"),
		), ctx); err != nil {
			return err
		}
		if _, err := things.Call("settlePending", pending, ctx); err != nil {
			return err
		}
	}

	allQuery := values.Queries("rows")["all"]
	var after *string
	for {
		page, err := allQuery.Page(delta.NewJsonObject(0), recoveryPage, ctx, contracts.QueryPageOptions{After: after})
		if err != nil {
			return err
		}
		for _, item := range page.Items {
			rowObj := item.(*delta.JsonObject)
			boundRaw, err := things.Call("isBound", delta.JsonObjectOf(
				"thing", jsonString(rowObj, "thing"),
				"tokenHash", jsonString(rowObj, "tokenHash"),
				"reference", jsonString(rowObj, "reference"),
				"vault", jsonString(rowObj, "vault"),
			), ctx)
			if err != nil {
				return err
			}
			if bound, _ := boundRaw.(bool); !bound {
				if _, err := values.Call("discard", delta.JsonObjectOf(
					"reference", jsonString(rowObj, "reference"),
					"revision", jsonString(rowObj, "revision"),
				), ctx); err != nil {
					return err
				}
			}
		}
		if page.Next == nil {
			return nil
		}
		after = page.Next
	}
}

func requiredBinding(ctx context.Context, things *host.Reference, thing ThingID, token string) (boundValue, error) {
	binding, found, err := bindingByHash(ctx, things, thing, HashToken(token))
	if err != nil {
		return boundValue{}, err
	}
	if !found {
		return boundValue{}, SecretError(ErrAccessDenied)
	}
	return binding, nil
}

func requiredRow(ctx context.Context, values *host.Reference, binding boundValue) (EncryptedRow, error) {
	raw, err := values.Call("read", binding.toJSON(), ctx)
	if err != nil {
		return EncryptedRow{}, SecretError(ErrAccessDenied)
	}
	if raw == nil {
		return EncryptedRow{}, SecretError(ErrItemMissing)
	}
	obj, ok := raw.(*delta.JsonObject)
	if !ok {
		return EncryptedRow{}, SecretError(ErrAccessDenied)
	}
	keyRef := jsonString(obj, "keyReference")
	rev := jsonString(obj, "revision")
	if !validOpaqueID(keyRef) || !validOpaqueID(rev) {
		return EncryptedRow{}, SecretError(ErrAccessDenied)
	}
	return EncryptedRow{
		ValueBinding: ValueBinding{
			TokenHash:    jsonString(obj, "tokenHash"),
			Reference:    jsonString(obj, "reference"),
			Thing:        jsonString(obj, "thing"),
			Vault:        jsonString(obj, "vault"),
			KeyReference: keyRef,
			Revision:     rev,
		},
		EncryptedParts: EncryptedParts{
			Nonce:      jsonString(obj, "nonce"),
			Ciphertext: jsonString(obj, "ciphertext"),
			Tag:        jsonString(obj, "tag"),
		},
	}, nil
}

func encryptForVault(
	ctx context.Context,
	custodian KeyCustodian,
	binding boundValue,
	revision string,
	value []byte,
) (*delta.JsonObject, error) {
	return vaultCall(func() (*delta.JsonObject, error) {
		keyRef, key, err := custodian.ActiveKey(ctx, binding.vault)
		if err != nil {
			return nil, err
		}
		return withKey(key, func(k []byte) (*delta.JsonObject, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			vb := ValueBinding{
				TokenHash:    binding.tokenHash,
				Reference:    binding.reference,
				Thing:        binding.thing,
				Vault:        binding.vault,
				KeyReference: keyRef,
				Revision:     revision,
			}
			parts, err := Encrypt(vb, value, k)
			if err != nil {
				return nil, err
			}
			return delta.JsonObjectOf(
				"reference", vb.Reference,
				"tokenHash", vb.TokenHash,
				"thing", vb.Thing,
				"vault", vb.Vault,
				"keyReference", vb.KeyReference,
				"nonce", parts.Nonce,
				"ciphertext", parts.Ciphertext,
				"tag", parts.Tag,
				"revision", vb.Revision,
			), nil
		})
	})
}

func vaultCall[T any](call func() (T, error)) (T, error) {
	v, err := call()
	if err != nil {
		var zero T
		return zero, SanitizeVaultError(err)
	}
	return v, nil
}

func withKey[T any](key []byte, use func([]byte) (T, error)) (T, error) {
	defer ZeroBytes(key)
	if len(key) != SecretKeyBytes {
		var zero T
		return zero, SecretError(ErrVaultFailed)
	}
	return use(key)
}

func validOpaqueID(s string) bool {
	return len(s) > 0 && len(s) <= 200
}

func bindingByHash(ctx context.Context, things *host.Reference, thing ThingID, tokenHash string) (boundValue, bool, error) {
	oneQuery := things.Queries("secrets")["one"]
	if oneQuery == nil {
		return boundValue{}, false, errors.New("secrets: ThingSecrets missing secrets.one query")
	}
	page, err := oneQuery.Page(
		delta.JsonObjectOf("tokenHash", tokenHash, "thing", thing),
		1,
		ctx,
		contracts.QueryPageOptions{},
	)
	if err != nil {
		return boundValue{}, false, err
	}
	if len(page.Items) == 0 {
		return boundValue{}, false, nil
	}
	obj := page.Items[0].(*delta.JsonObject)
	return boundValue{
		tokenHash: jsonString(obj, "tokenHash"),
		thing:     jsonString(obj, "thing"),
		vault:     jsonString(obj, "vault"),
		reference: jsonString(obj, "reference"),
	}, true, nil
}

func retireThingSecrets(ctx context.Context, records, values *host.Reference, thing ThingID) error {
	ofThing := records.Queries("secrets")["ofThing"]
	if ofThing == nil {
		return errors.New("secrets: SecretRecords missing secrets.ofThing query")
	}
	for {
		page, err := ofThing.Page(
			delta.JsonObjectOf("thing", thing),
			cleanupPage,
			ctx,
			contracts.QueryPageOptions{},
		)
		if err != nil {
			return err
		}
		if len(page.Items) == 0 {
			return nil
		}
		for _, item := range page.Items {
			obj := item.(*delta.JsonObject)
			b := boundValue{
				tokenHash: jsonString(obj, "tokenHash"),
				thing:     jsonString(obj, "thing"),
				vault:     jsonString(obj, "vault"),
				reference: jsonString(obj, "reference"),
			}
			if err := removeValue(ctx, records, values, b); err != nil {
				return err
			}
		}
	}
}

func removeValue(ctx context.Context, records, values *host.Reference, b boundValue) error {
	if _, err := values.Call("remove", b.toJSON(), ctx); err != nil {
		return err
	}
	_, err := records.Call("remove", delta.JsonObjectOf("tokenHash", b.tokenHash, "thing", b.thing), ctx)
	return err
}
