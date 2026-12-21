// SPDX-License-Identifier: MIT
import { createPrivateKey, createPublicKey, sign, verify } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';

const pem = process.env.PIG_ROAM_UPDATE_SIGNING_KEY;
if (!pem) {
  console.log('PIG_ROAM_UPDATE_SIGNING_KEY unset; skipping update signature.');
} else {
  const key = createPrivateKey(pem);
  if (key.asymmetricKeyType !== 'ed25519') throw new Error('Expected an Ed25519 signing key');
  const trust = readFileSync(new URL('./update-trust.pem', import.meta.url), 'utf8');
  const root = createPublicKey(trust);
  if (root.asymmetricKeyType !== 'ed25519' || root.export({ type: 'spki', format: 'pem' }) !== trust.replaceAll('\r\n', '\n')) {
    throw new Error('Expected one Ed25519 public key in update-trust.pem');
  }
  const path = 'release/update.json';
  const data = readFileSync(path);
  const signature = sign(null, data, key);
  if (!verify(null, data, root, signature)) throw new Error('Update signature does not match update-trust.pem');
  writeFileSync(path + '.sig', signature.toString('base64') + '\n', { flag: 'wx' });
}
