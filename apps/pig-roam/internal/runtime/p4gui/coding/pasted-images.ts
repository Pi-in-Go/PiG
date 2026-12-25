// SPDX-License-Identifier: MIT

/** The pictures of a paste, each with a name. Text that comes with them is pasted as text; without any, the paste is taken. */
export function pastedImages(ev: ClipboardEvent): File[] {
	const from = ev.clipboardData;
	if (!from) return [];
	const pictures = (files: readonly (File | null)[]) => files.filter((f): f is File => Boolean(f?.type.startsWith("image/")));
	let images = pictures(Array.from(from.items ?? []).filter((item) => item.kind === "file").map((item) => item.getAsFile()));
	if (!images.length) images = pictures(Array.from(from.files ?? []));
	if (images.length && !from.getData("text/plain")) ev.preventDefault();
	const at = Date.now();
	return images.map((file, i) => {
		if (file.name.trim()) return file;
		const kind = file.type.slice("image/".length).replace(/[^a-z0-9]/gi, "") || "png";
		return new File([file], `pasted-image-${at}${images.length > 1 ? `-${i + 1}` : ""}.${kind}`, { type: file.type });
	});
}
