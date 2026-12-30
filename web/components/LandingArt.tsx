import type { CSSProperties } from "react";
import { HoverGift } from "./GiftAnimation";

// Decorative model picks for the landing page. They are not market data.
// Model path, horizontal and vertical center (%), size (px).
type Spot = [string, number, number, number];
const scenes: Record<"intro" | "history" | "traits" | "api", Spot[]> = {
  intro: [
    ["iongem/Sapphire", 9, 17, 108], ["lovepotion/Juliet", 89, 15, 124],
    ["tamagadget/Pixel Pink", 15, 62, 84], ["tophat/Celestial", 86, 60, 96],
  ],
  history: [
    ["genielamp/Mystic Aura", 57, 17, 100], ["berrybox/Purple Ribbon", 93, 24, 84],
    ["snowglobe/Autumn", 91, 80, 112], ["valentinebox/Infinity", 56, 84, 80],
  ],
  traits: [
    ["jesterhat/Joy Dance", 8, 15, 104], ["electricskull/Starborn", 43, 20, 80],
    ["lunarsnake/Prismatic", 41, 82, 108], ["easteregg/Stained Glass", 7, 78, 88],
  ],
  api: [
    ["miragelamp/Dream Prism", 58, 14, 92], ["trappedheart/Fire and Ice", 92, 28, 108],
    ["cookieheart/Cold Mint", 90, 82, 84], ["skystilettos/Pixie Dust", 57, 83, 100],
  ],
};

export function Floaters({ scene }: { scene: keyof typeof scenes }) {
  return <div aria-hidden>
    {scenes[scene].map(([model, x, y, size], i) => (
      <span key={model} className="floater" style={{
        left: x + "%", top: y + "%", "--size": size + "px",
        "--time": 4 + i * .9 + "s", "--delay": -i * 1.3 + "s",
      } as CSSProperties}>
        <HoverGift path={encodeURI(model)} size={size} />
      </span>
    ))}
  </div>;
}

const rows = [
  ["partysparkler/Purple Rain", "moneypot/Aquarium", "bowtie/Velvet Gold", "witchhat/Bat Swarm",
    "candycane/Pink Mango", "lolpop/Celestia", "crystalball/Rainbow", "eternalrose/Ember Spark"],
  ["diamondring/Ocean Gem", "magicpotion/Mad Magenta", "perfumebottle/Aurora Joy", "gemsignet/Helios",
    "moonpendant/Silver Moon", "sakuraflower/Floravelle", "icecream/Strawberry", "hexpot/Blue Inferno"],
];

export function Showcase() {
  return <section className="showcase" aria-label="Gift gallery">
    <h2>Every gift has its own look</h2>
    {rows.map((row, r) => (
      <div key={r} className={r ? "marquee reverse" : "marquee"} aria-hidden>
        {/* The second copy closes the loop without a jump. */}
        {[0, 1].map(copy => (
          <ul key={copy} aria-hidden={copy ? true : undefined}>
            {row.map(model => <li key={model}><HoverGift path={encodeURI(model)} size={108} /></li>)}
          </ul>
        ))}
      </div>
    ))}
  </section>;
}
