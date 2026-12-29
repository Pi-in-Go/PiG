// SPDX-License-Identifier: MIT
// PiG's easter eggs (D87), as its terminal has them: `/pigsayhi` or `/arminsayshi` in a message box, and a click on the
// logo while Home is already open. The pig itself is an asset that loads when it first plays.

const WORDS = ["/pigsayhi", "/arminsayshi"];
const PIG = "/plugins/@pig-roam/gui-chrome-shell/assets/pig-egg.js";

/** Loads the pig once; it then plays on `pig-roam:egg`. (The plugins are packed as scripts, where `import()` is no more.) */
export function playEgg(logo?: Element | null): void {
  const play = () => void dispatchEvent(new CustomEvent("pig-roam:egg", { detail: logo }));
  if (document.querySelector(`script[src="${PIG}"]`)) return play();
  const script = document.createElement("script");
  script.type = "module";
  script.src = PIG;
  script.addEventListener("load", play);
  script.addEventListener("error", () => {
    script.remove();
    console.warn("The pig did not load");
  });
  document.head.append(script);
}

/** `atHome` says whether Home is open with nothing over it, where a click on the logo has nothing else to do. */
export function listenForEggs(atHome: () => boolean, play: (logo?: Element | null) => void = playEgg): () => void {
  // A message box announces what is about to be sent; words that play the pig are taken here and not sent.
  const typed = (event: Event) => {
    if (!WORDS.includes((event as CustomEvent<string>).detail)) return;
    event.preventDefault();
    play();
  };
  // Before the logo's own click, which opens Home. A key press on the logo is no click, and plays nothing.
  const clicked = (event: MouseEvent) => {
    const logo = (event.target as Element | null)?.closest?.("[data-pig-roam-brand], .rh-pig");
    if (logo && event.detail > 0 && atHome()) play(logo.querySelector("img") ?? logo);
  };
  addEventListener("pig-roam:typed", typed);
  addEventListener("click", clicked, true);
  return () => {
    removeEventListener("pig-roam:typed", typed);
    removeEventListener("click", clicked, true);
  };
}
