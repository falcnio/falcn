import type { CSSProperties } from "react";
import { HoverGift } from "./GiftAnimation";

// Reserve each collection for a single spot, including across sections.
// Layout-specific coordinates keep the artwork out of the content columns.
// Model path, horizontal/vertical center (%), maximum width (px), tilt (degrees).
type Spot = [string, number, number, number, number];
const spots: Record<string, Spot[]> = {
  login: [
    ["astralshard/Amethyst", 7, 11, 68, -18],
    ["diamondring/Ocean Gem", 43, 9, 52, 18],
    ["magicpotion/Mad Magenta", 96, 20, 73, 16],
    ["eternalrose/Ember Spark", 3.4, 63, 61, -22],
    ["crystalball/Rainbow", 35, 91, 60, 13],
    ["perfumebottle/Aurora Joy", 93, 83, 76, -16],
    ["lovecandle/Blue Vapor", 45, 74, 45, -21],
    ["gemsignet/Helios", 25, 6, 45, 13],
    ["moonpendant/Silver Moon", 96, 55, 54, 11],
    ["sakuraflower/Floravelle", 60, 93, 55, -19],
    ["artisanbrick/Retro Player", 8, 93, 47, 16],
  ],
  intro: [
    ["iongem/Sapphire", 4, 34, 69, -21],
    ["bondedring/Spectrum", 34, 7, 50, 22],
    ["lovepotion/Juliet", 96, 50, 66, 16],
    ["lushbouquet/Tulips", 15, 77, 66, -24],
    ["tamagadget/Pixel Pink", 65, 8, 46, -12],
    ["holidaydrink/Cyber Mix", 33, 74, 49, 21],
    ["hypnolollipop/Summer Bliss", 4, 69, 45, -13],
    ["stellarrocket/Telegram", 95, 16, 59, 14],
    ["skullflower/Peony", 51, 5, 44, 16],
    ["tophat/Celestial", 67, 76, 42, -21],
    ["icecream/Strawberry", 94, 74, 47, 11],
  ],
  history: [
    ["berrybox/Purple Ribbon", 25, 10, 51, -12],
    ["genielamp/Mystic Aura", 51, 28, 75, 16],
    ["snowglobe/Autumn", 91, 13, 62, -13],
    ["valentinebox/Infinity", 44, 81, 72, 24],
    ["instantramen/Shrimp", 93, 66, 54, 23],
    ["sleighbell/Faint Pearl", 70, 90, 47, -8],
    ["partysparkler/Purple Rain", 9, 91, 57, -17],
    ["bdaycandle/Twilight Beam", 67, 12, 59, 16],
    ["eternalcandle/Carnation", 48, 54, 55, 18],
    ["nailbracelet/Blue Velvet", 96, 35, 64, -18],
    ["flyingbroom/Pop Art", 38, 15, 45, 12],
    ["spicedwine/Aqua Vita", 83, 82, 52, 14],
    ["heroichelmet/Gladiator", 57, 70, 49, -10],
  ],
  traits: [
    ["jesterhat/Joy Dance", 8, 12, 71, 18],
    ["electricskull/Starborn", 44, 23, 59, -19],
    ["lunarsnake/Prismatic", 82, 7, 46, 12],
    ["gingercookie/Pink Molasses", 8, 76, 58, -19],
    ["easteregg/Stained Glass", 51, 76, 69, -11],
    ["restlessjar/Neon Crystals", 31, 89, 54, 18],
    ["witchhat/Bat Swarm", 24, 11, 53, -16],
    ["candycane/Pink Mango", 4, 44, 60, -13],
    ["recordplayer/Yellow Line", 54, 42, 57, 16],
    ["moussecake/Starry Night", 40, 66, 46, 10],
    ["cloverpin/Golden Ticket", 64, 10, 52, 8],
    ["bowtie/Velvet Gold", 70, 91, 67, -15],
    ["inputkey/Switch", 46, 94, 42, 13],
  ],
  api: [
    ["miragelamp/Dream Prism", 28, 9, 54, -8],
    ["trappedheart/Fire and Ice", 52, 20, 66, 21],
    ["skystilettos/Pixie Dust", 94, 30, 61, -10],
    ["cookieheart/Cold Mint", 47, 73, 66, 21],
    ["spyagaric/Lava Lamp", 86, 84, 74, -15],
    ["timelessbook/Token Vault", 60, 91, 46, -13],
    ["durovsglasses/Thug Life", 12, 90, 69, -13],
    ["moneypot/Aquarium", 95, 61, 53, 20],
    ["starnotepad/Skies Above", 73, 13, 60, -18],
    ["hexpot/Blue Inferno", 51, 49, 52, 15],
    ["finepen/Crystal Spire", 37, 94, 46, -23],
    ["lolpop/Celestia", 6, 8, 48, -16],
    ["hangingstar/Azure Lagoon", 68, 77, 53, 12],
  ],
};

export default function GiftBackdrop({ scene }: { scene: "login" | "intro" | "history" | "traits" | "api" }) {
  return (
    <div className={"gift-backdrop backdrop-" + scene} aria-hidden>
      {spots[scene].map(([model, x, y, size, tilt]) => (
        <HoverGift
          key={model}
          path={encodeURI(model)}
          size={size}
          style={{ left: x + "%", top: y + "%", "--size": size + "px", rotate: tilt + "deg" } as CSSProperties}
        />
      ))}
    </div>
  );
}
