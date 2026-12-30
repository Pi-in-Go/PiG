// Faithful pure-DOM port of upstream v1.10.0 apps/p4/plugins/providers/sign-in-make.tsx.
// Wraps renderSignInForm and reports MakeState ("missing" until sign-in completes, then "ready").

import { providerMessages } from "./messages.ts";
import { renderSignInForm, type SignInFormController, type SignInFormOptions } from "./sign_in_form.ts";

export type SignInMakeState =
  | { readonly kind: "missing"; readonly line: string }
  | { readonly kind: "ready"; readonly input: { readonly attempt: string } };

export interface SignInMakeOptions {
  readonly flow: string;
  readonly providerName: string;
  readonly flows?: SignInFormOptions["flows"];
  readonly attempt?: SignInFormOptions["attempt"];
  readonly onStart?: SignInFormOptions["onStart"];
  readonly onAnswer?: SignInFormOptions["onAnswer"];
  readonly onCancel?: SignInFormOptions["onCancel"];
  readonly onState: (state: SignInMakeState) => void;
}

export function renderSignInMake(container: HTMLElement, opts: SignInMakeOptions): SignInFormController {
  const report = (attemptId: string | undefined) => {
    if (attemptId === undefined) {
      opts.onState({ kind: "missing", line: providerMessages.finishSignIn });
    } else {
      opts.onState({ kind: "ready", input: { attempt: attemptId } });
    }
  };

  report(undefined);

  return renderSignInForm(container, {
    flow: opts.flow,
    name: opts.providerName,
    flows: opts.flows,
    attempt: opts.attempt,
    onStart: opts.onStart,
    onAnswer: opts.onAnswer,
    onCancel: opts.onCancel,
    onDone: (attemptId) => report(attemptId),
    onUndone: () => report(undefined),
  });
}
