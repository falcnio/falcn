"use client";

import Link from "next/link";
import GiftBackdrop from "./GiftBackdrop";
import { useEffect, useRef, useState } from "react";
import { GiftAnimation, HoverGift, gifts } from "./GiftAnimation";
import { MarketingHeader, MarketingFooter } from "./Marketing";
import { Icon } from "./Icons";

const nextIndex = (n: number) => (n + gifts.length) % gifts.length;

export default function LandingPage() {
  const [index, select] = useState(0);
  const [reduced, setReduced] = useState(true);
  const story = useRef<HTMLElement>(null);
  const gift = gifts[index];

  useEffect(() => {
    const media = window.matchMedia("(prefers-reduced-motion: reduce)");
    const change = () => setReduced(media.matches);
    change();
    media.addEventListener("change", change);
    return () => media.removeEventListener("change", change);
  }, []);

  // Keep the same TGS player throughout the story. The scroll path is
  // translation only. The artwork never turns edge-on or changes size.
  useEffect(() => {
    const root = story.current!;
    const stage = root.querySelector<HTMLElement>(".stage")!;
    const intro = root.querySelector<HTMLElement>(".intro")!;
    const next = root.querySelector<HTMLElement>("#explore")!;
    if (reduced) {
      stage.style.removeProperty("transform");
      intro.removeAttribute("style");
      return;
    }
    let frame = 0;
    const clamp = (n: number) => Math.max(0, Math.min(1, n));
    const ease = (n: number) => (1 - Math.cos(Math.PI * clamp(n))) / 2;
    function draw() {
      frame = 0;
      const height = intro.offsetHeight;
      const section = next.offsetHeight;
      const scroll = Math.max(0, window.scrollY);
      const first = scroll / height;
      const p = (scroll - height) / section;

      // Only the artwork moves independently. Headings and descriptions
      // stay in normal document flow, fully opaque at all scroll positions.
      const mobile = window.innerWidth <= 740;
      const side = mobile ? 24 : 23;
      const crossing = (n: number) => ease((n - .26) / .48);
      const x = side * (ease(first / .84) - 2 * crossing(p) + 2 * crossing(p - 1));
      const y = (mobile ? .09 : .025) * ease(first)
        + .045 * Math.sin(Math.PI * (first < 1 ? -first : p));
      stage.style.transform = `translate3d(calc(-50% + ${x}vw),calc(-50% + ${height * y}px),0)`;
      intro.style.setProperty("--control-hit", first > .1 ? "none" : "auto");
      intro.style.setProperty("--action-hit", first > .22 ? "none" : "auto");
      intro.style.setProperty("--controls", String(1 - ease(first / .13)));
      intro.style.setProperty("--actions", String(1 - ease((first - .08) / .19)));
    }
    const update = () => { if (!frame) frame = requestAnimationFrame(draw); };
    draw();
    window.addEventListener("scroll", update, { passive: true });
    window.addEventListener("resize", update);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("scroll", update);
      window.removeEventListener("resize", update);
    };
  }, [reduced]);

  function choose(n: number) {
    select(nextIndex(n));
  }

  return <div className="landing" data-palette={index} data-still={reduced}>
    <div key={index} className="palette-wipe" aria-hidden />
    <MarketingHeader home />
    <main id="main-content" className="story" ref={story}>
      <div className="pin"><div className="stage">
        <GiftAnimation key={index} index={index} paused={reduced} />
      </div></div>
      <section className="scene intro">
        <GiftBackdrop scene="intro" />
        <h1><span className="sr-only">Falcn — Telegram collectible gifts and API</span>
          <button className="word" type="button" aria-label="Next featured gift" onClick={() => choose(index + 1)}>FALCN</button>
        </h1>
        {[1, 2, 3].map((offset) => {
          const n = nextIndex(index + offset);
          return <button key={offset} className={"mini mini-" + offset} onClick={() => choose(n)}
            aria-label={"Show " + gifts[n].name + " — " + gifts[n].model}>
            <HoverGift key={n} path={gifts[n].path} />
          </button>;
        })}
        <div className="gift-controls">
          <button aria-label="Previous gift" onClick={() => choose(index - 1)}><Icon name="chevron" style={{ transform: "rotate(180deg)" }} /></button>
          <span aria-live="polite">{gift.name}<small>{gift.model}</small></span>
          <button aria-label="Next gift" onClick={() => choose(index + 1)}><Icon name="chevron" /></button>
        </div>
        <div className="scene-low">
          <p>Sharp eyes on Telegram gifts. Explore traits, prices and history in one place.</p>
          <div className="scene-actions">
            <a className="button" href="#explore">How it works <span aria-hidden>↓</span></a>
            <Link className="button button-primary" href="/collections" prefetch={false}>Explore gifts <Icon name="arrow" /></Link>
          </div>
        </div>
      </section>
      <section className="scene" id="explore">
        <GiftBackdrop scene="history" />
        <div className="panel">
          <h2>Gift<br />by <em>gift.</em></h2>
          <div className="scene-low"><p>Follow a collectible’s recorded history and compare saved listings across marketplaces.</p>
          <Link className="button button-primary" href="/collections" prefetch={false}>Collections <Icon name="arrow" /></Link></div>
        </div>
      </section>
      <section className="scene traits">
        <GiftBackdrop scene="traits" />
        <div className="panel">
          <h2>Model,<br />backdrop,<br /><em>symbol.</em></h2>
          <div className="scene-low"><p>Filter by the three traits that set a gift apart. Compare up to four finds side by side.</p>
          <Link className="button button-primary" href="/search" prefetch={false}>Search gifts <Icon name="search" /></Link></div>
        </div>
      </section>
      <section className="scene api-scene">
        <GiftBackdrop scene="api" />
        <div className="panel">
          <h2>One API,<br /><em>three</em><br />markets.</h2>
          <div className="scene-low"><p>Look up Telegram gifts, collectible usernames and +888 numbers with the Falcn API.</p>
          <Link className="button button-primary" href="/developers" prefetch={false}>Read the docs <Icon name="code" /></Link></div>
        </div>
      </section>
    </main>
    <MarketingFooter />
  </div>;
}
