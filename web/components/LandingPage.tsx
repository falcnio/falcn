"use client";

import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { MarketingHeader, MarketingFooter } from "./Marketing";
import { Icon } from "./Icons";
import { GiftAnimation, gifts } from "./GiftAnimation";
import { Floaters, Showcase } from "./LandingArt";

export default function LandingPage() {
  const [index, select] = useState(0);
  const gift = gifts[index];
  const choose = (n: number) => select((n + gifts.length) % gifts.length);
  const [reduced, setReduced] = useState(true);
  const story = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const media = window.matchMedia("(prefers-reduced-motion: reduce)");
    const change = () => setReduced(media.matches);
    change();
    media.addEventListener("change", change);
    return () => media.removeEventListener("change", change);
  }, []);

  // Keep the same featured gift throughout the story. The scroll path is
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
      intro.style.setProperty("--action-hit", first > .22 ? "none" : "auto");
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

  return <div className="landing" data-still={reduced}>
    <MarketingHeader home />
    <main id="main-content">
    <div className="story" ref={story}>
      <div className="pin"><div className="stage">
        <span className="halo" />
        <GiftAnimation key={index} index={index} paused={reduced} />
      </div></div>
      <section className="scene intro">
        <Floaters scene="intro" />
        <h1><span className="sr-only">Falcn — Telegram collectible gifts and API</span>
          <span className="word" aria-hidden>FALCN</span>
        </h1>
        <div className="gift-controls">
          <button type="button" aria-label="Previous gift" onClick={() => choose(index - 1)}><Icon name="chevron" style={{ transform: "rotate(180deg)" }} /></button>
          <span aria-live="polite">{gift.name}<small>{gift.model}</small></span>
          <button type="button" aria-label="Next gift" onClick={() => choose(index + 1)}><Icon name="chevron" /></button>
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
        <Floaters scene="history" />
        <div className="panel">
          <h2>Gift<br />by <em>gift.</em></h2>
          <div className="scene-low"><p>Follow a collectible’s recorded history and compare saved listings across marketplaces.</p>
          <Link className="button button-primary" href="/collections" prefetch={false}>Collections <Icon name="arrow" /></Link></div>
        </div>
      </section>
      <section className="scene traits">
        <Floaters scene="traits" />
        <div className="panel">
          <h2>Model,<br />backdrop,<br /><em>symbol.</em></h2>
          <div className="scene-low"><p>Filter by the three traits that set a gift apart. Compare up to four finds side by side.</p>
          <Link className="button button-primary" href="/search" prefetch={false}>Search gifts <Icon name="search" /></Link></div>
        </div>
      </section>
      <section className="scene api-scene">
        <Floaters scene="api" />
        <div className="panel">
          <h2>One API,<br /><em>three</em><br />markets.</h2>
          <div className="scene-low"><p>Look up Telegram gifts, collectible usernames and +888 numbers with the Falcn API.</p>
          <Link className="button button-primary" href="/developers" prefetch={false}>Read the docs <Icon name="code" /></Link></div>
        </div>
      </section>
    </div>
    <Showcase />
    </main>
    <MarketingFooter />
  </div>;
}
