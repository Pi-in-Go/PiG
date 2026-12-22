// Port of apps/p4/plugins/sessions/request-delivery.ts (Wave 19C: b4b8ee3ae, 1bef2bbfe).
// Validates and dispatches settlement wakes (`kind: "wake"`) without rounding out-of-range task IDs.

export type RequestWakeDelivery = {
  readonly kind: "wake";
  readonly task: string;
  readonly request: string;
  readonly status: "resolved" | "declined" | "expired" | "closed";
  readonly result?: unknown;
};

export type RequestDeliveryOutcome =
  | { readonly kind: "delivered"; readonly entry: string }
  | { readonly kind: "gone" };

/** Parses a decimal task ID strictly as a safe non-negative integer; rejects rounding/non-digits. */
export function parseSafeTaskId(raw: string): number | undefined {
  if (!/^\d+$/.test(raw)) return undefined;
  const num = Number(raw);
  if (!Number.isSafeInteger(num) || String(num) !== raw.replace(/^0+(?=\d)/, "")) return undefined;
  return num;
}

/**
 * Delivers a `notice: false` request settlement wake signal to the task that raised it.
 * Returns `{ kind: "gone" }` for out-of-range task IDs or ended tasks.
 */
export async function deliverRequestWake(
  delivery: RequestWakeDelivery,
  signalFn: (
    taskId: number,
    requestId: string,
    payload: { readonly status: RequestWakeDelivery["status"]; readonly result?: unknown }
  ) => Promise<"delivered" | "duplicate" | "gone">
): Promise<RequestDeliveryOutcome> {
  const taskId = parseSafeTaskId(delivery.task);
  if (taskId === undefined) return { kind: "gone" };
  const payload =
    delivery.result === undefined
      ? { status: delivery.status }
      : { status: delivery.status, result: delivery.result };
  const sent = await signalFn(taskId, delivery.request, payload);
  return sent === "delivered" || sent === "duplicate"
    ? { kind: "delivered", entry: "" }
    : { kind: "gone" };
}
