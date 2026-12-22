// Port of apps/p4/plugins/transcript/attachers.tsx
// Coordinates pluggable file attachers in registration order; selects the first active handler.

import type { AttachHandler } from "./types.ts";

export interface AttacherRegistry {
	register(part: string, handler: AttachHandler | undefined): () => void;
	current(): AttachHandler | undefined;
	subscribe(fn: (handler: AttachHandler | undefined) => void): () => void;
}

export function createAttacherRegistry(): AttacherRegistry {
	const order: string[] = [];
	const reports = new Map<string, AttachHandler>();
	const listeners = new Set<(handler: AttachHandler | undefined) => void>();

	const active = (): AttachHandler | undefined => {
		for (const part of order) {
			const h = reports.get(part);
			if (h) return h;
		}
		return undefined;
	};

	const notify = () => {
		const next = active();
		for (const fn of [...listeners]) fn(next);
	};

	return {
		register(part, handler) {
			if (!order.includes(part)) order.push(part);
			if (handler) reports.set(part, handler);
			else reports.delete(part);
			notify();
			return () => {
				reports.delete(part);
				const idx = order.indexOf(part);
				if (idx >= 0) order.splice(idx, 1);
				notify();
			};
		},
		current: active,
		subscribe(fn) {
			listeners.add(fn);
			return () => listeners.delete(fn);
		},
	};
}
