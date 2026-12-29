// Port of apps/p4/plugins/transcript/upload-notices.tsx
// Displays live warning notices for oversized/left-out files and negative notices with Retry for failed uploads.

import { ATTACH_MAX, msg, type UploadNoticeState } from "./types.ts";

const LIMIT_LABEL = `${Math.round(ATTACH_MAX / (1024 * 1024))} MB`;

/** A structured or plain failure reason (Wave 19C uploads.ts / upload-notices.tsx). */
export type StructuredUploadFailure =
	| string
	| { readonly kind: "message"; readonly text: string }
	| { readonly kind: "gone"; readonly name: string };

/** Formats a failed upload as one whole sentence in the reader's language. */
export function formatUploadFailure(name: string, why: StructuredUploadFailure): string {
	if (typeof why === "string") return msg.didntUploadOne(name, why);
	if (why.kind === "gone") return msg.uploadGone(why.name || name);
	return why.text;
}

/** True when a failure already reports that the upload handler is gone so repeated retries are no-ops. */
export function saysGone(why: StructuredUploadFailure): boolean {
	return typeof why !== "string" && why.kind === "gone";
}

export interface UploadNoticesHandle {
	readonly el: HTMLElement;
	readonly update: (state: UploadNoticeState) => void;
}

export function createUploadNotices(opts: {
	readonly initial?: UploadNoticeState;
	readonly onRetry: () => void;
	readonly onDismissFailed: () => void;
	readonly onDismissLeftOut: () => void;
	readonly onFocusComposer?: () => void;
}): UploadNoticesHandle {
	const root = document.createElement("div");
	root.className = "pg-tr-upload-notices";
	root.dataset.uploadNotices = "";

	const render = (state: UploadNoticeState) => {
		const nodes: HTMLElement[] = [];

		if (state.leftOut.length > 0) {
			const notice = document.createElement("div");
			notice.className = "pg-tr-notice";
			notice.dataset.notice = "warning";
			notice.dataset.semantic = "warning";
			notice.dataset.uploadLeftOut = "";
			notice.setAttribute("role", "status");
			notice.setAttribute("aria-live", "polite");

			const title = document.createElement("span");
			title.textContent = msg.leftOut(state.leftOut, LIMIT_LABEL);

			const closeBtn = document.createElement("button");
			closeBtn.type = "button";
			closeBtn.className = "pg-tr-btn";
			closeBtn.setAttribute("aria-label", msg.close);
			closeBtn.dataset.uploadDismissLeftOut = "";
			closeBtn.textContent = "×";
			closeBtn.addEventListener("click", () => {
				opts.onDismissLeftOut();
				opts.onFocusComposer?.();
			});

			notice.append(title, closeBtn);
			nodes.push(notice);
		}

		if (state.failed.length > 0) {
			const notice = document.createElement("div");
			notice.className = "pg-tr-notice";
			notice.dataset.notice = "negative";
			notice.dataset.semantic = "negative";
			notice.dataset.uploadFailed = "";
			notice.setAttribute("role", "alert");

			const title = document.createElement("span");
			title.textContent = msg.didntUpload(state.failed);

			const actions = document.createElement("div");
			actions.className = "pg-tr-notice-actions";

			const retryBtn = document.createElement("button");
			retryBtn.type = "button";
			retryBtn.className = "pg-tr-btn";
			retryBtn.dataset.uploadRetry = "";
			retryBtn.textContent = msg.retry;
			retryBtn.addEventListener("click", () => {
				opts.onRetry();
			});

			const closeBtn = document.createElement("button");
			closeBtn.type = "button";
			closeBtn.className = "pg-tr-btn";
			closeBtn.setAttribute("aria-label", msg.close);
			closeBtn.dataset.uploadDismissFailed = "";
			closeBtn.textContent = "×";
			closeBtn.addEventListener("click", () => {
				opts.onDismissFailed();
				opts.onFocusComposer?.();
			});

			actions.append(retryBtn, closeBtn);
			notice.append(title, actions);
			nodes.push(notice);
		}

		root.replaceChildren(...nodes);
	};

	render(opts.initial ?? { failed: [], leftOut: [] });

	return {
		el: root,
		update: render,
	};
}
