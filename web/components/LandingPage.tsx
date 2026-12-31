"use client";

import Link from "next/link";
import { useEffect, useRef, useState, type CSSProperties } from "react";
import { Icon, GitHubIcon } from "./Icons";
import { GiftAnimation, GiftPoster, gifts } from "./GiftAnimation";

const tickerItems = [
  { label: "Gifts", accent: false },
  { label: "Usernames", accent: true },
  { label: "+888 numbers", accent: false },
  { label: "Traits", accent: true },
  { label: "Owner wallets", accent: false },
  { label: "Recorded history", accent: true },
];

const webLabels = [
  "backdrop",
  "model",
  "pattern",
  "rarity",
  "floor",
  "history",
  "wallet",
  "stars",
  "gram",
  "usernames",
  "+888",
  "traits",
  "listings",
  "supply",
  "ton nft",
  "openapi",
];

function hexToRgb(hex: string): [number, number, number] {
  const clean = hex.replace("#", "");
  const n = Number.parseInt(clean, 16);
  if (Number.isNaN(n)) return [46, 166, 255];
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

export default function LandingPage() {
  const [index, setIndex] = useState(0);
  const [switching, setSwitching] = useState(false);
  const [reduced, setReduced] = useState(false);
  const [progress, setProgress] = useState(0);

  const rootRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const stageRef = useRef<HTMLDivElement>(null);
  const timerRef = useRef<number | null>(null);
  const switchRef = useRef<number | null>(null);
  const reducedRef = useRef(false);
  const accentRgbRef = useRef<[number, number, number]>(hexToRgb(gifts[0].accent));

  const gift = gifts[index];

  useEffect(() => {
    reducedRef.current = reduced;
  }, [reduced]);

  useEffect(() => {
    accentRgbRef.current = hexToRgb(gift.accent);
  }, [gift.accent]);

  // Respect system reduced-motion preference.
  useEffect(() => {
    const media = window.matchMedia("(prefers-reduced-motion: reduce)");
    const sync = () => setReduced(media.matches);
    sync();
    media.addEventListener("change", sync);
    return () => media.removeEventListener("change", sync);
  }, []);

  // Select a gift with a springy lens transition.
  const selectGift = (next: number) => {
    const target = ((next % gifts.length) + gifts.length) % gifts.length;
    if (target === index) return;
    if (switchRef.current) window.clearTimeout(switchRef.current);
    if (reducedRef.current) {
      setIndex(target);
      return;
    }
    setSwitching(true);
    switchRef.current = window.setTimeout(() => {
      setIndex(target);
      setSwitching(false);
    }, 220);
  };

  useEffect(() => {
    return () => {
      if (switchRef.current) window.clearTimeout(switchRef.current);
    };
  }, []);

  // Auto-cycle orbiting gifts every 4.5s unless reduced-motion is active.
  useEffect(() => {
    if (reduced) {
      if (timerRef.current) window.clearInterval(timerRef.current);
      return;
    }
    timerRef.current = window.setInterval(() => {
      setSwitching(true);
      if (switchRef.current) window.clearTimeout(switchRef.current);
      switchRef.current = window.setTimeout(() => {
        setIndex((current) => (current + 1) % gifts.length);
        setSwitching(false);
      }, 220);
    }, 4500);
    return () => {
      if (timerRef.current) window.clearInterval(timerRef.current);
    };
  }, [reduced, index]);

  // Top scroll progress bar.
  useEffect(() => {
    const update = () => {
      const scrollable = Math.max(1, document.documentElement.scrollHeight - window.innerHeight);
      setProgress(Math.min(1, Math.max(0, window.scrollY / scrollable)));
    };
    update();
    window.addEventListener("scroll", update, { passive: true });
    window.addEventListener("resize", update);
    return () => {
      window.removeEventListener("scroll", update);
      window.removeEventListener("resize", update);
    };
  }, []);

  // Scroll-triggered reveal animations.
  useEffect(() => {
    const root = rootRef.current;
    if (!root) return;
    const nodes = Array.from(root.querySelectorAll<HTMLElement>(".rv"));
    if (reduced) {
      nodes.forEach((node) => node.classList.add("in"));
      return;
    }
    root.classList.add("rv-ready");
    const observer = new IntersectionObserver(
      (entries) => {
        entries.forEach((entry) => {
          if (entry.isIntersecting) {
            entry.target.classList.add("in");
            observer.unobserve(entry.target);
          }
        });
      },
      { threshold: 0.14 },
    );
    nodes.forEach((node) => observer.observe(node));
    return () => observer.disconnect();
  }, [reduced]);

  // Organic luminous orb-weaver spider-web constellation canvas:
  // Hair-fine radial silk spokes + curved Bézier concentric silk rings + velocity sway +
  // traveling light sparks + weightless, strictly unique upright node labels.
  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;

    let raf = 0;
    let w = window.innerWidth;
    let h = window.innerHeight;
    const dpr = Math.min(window.devicePixelRatio || 1, 2);

    let targetX = w * 0.5;
    let targetY = h * 0.42;
    let curX = targetX;
    let curY = targetY;
    let velX = 0;
    let velY = 0;
    let pointerActive = false;
    let intensity = 0;
    let accentR = accentRgbRef.current[0];
    let accentG = accentRgbRef.current[1];
    let accentB = accentRgbRef.current[2];

    const ripples: { x: number; y: number; born: number }[] = [];

    const resize = () => {
      w = window.innerWidth;
      h = window.innerHeight;
      canvas.width = Math.floor(w * dpr);
      canvas.height = Math.floor(h * dpr);
      canvas.style.width = `${w}px`;
      canvas.style.height = `${h}px`;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    };
    resize();

    const count = 96;
    const nodes = Array.from({ length: count }, (_, i) => {
      const golden = (i * 0.61803398875) % 1;
      const ySeed = ((i + 0.5) / count + ((i * 37) % 17) * 0.008) % 1;
      return {
        x: golden,
        y: ySeed,
        vx: (((i % 9) - 4) * 0.000032),
        vy: -0.00006 - ((i % 7) * 0.000024),
        r: 0.9 + (i % 3) * 0.35,
        label: webLabels[i % webLabels.length],
        phase: i * 0.79,
      };
    });

    const onMove = (event: PointerEvent) => {
      if (event.pointerType === "touch") return;
      targetX = event.clientX;
      targetY = event.clientY;
      pointerActive = true;
    };
    const onLeave = () => {
      pointerActive = false;
    };
    const onDown = (event: PointerEvent) => {
      if (reducedRef.current) return;
      ripples.push({ x: event.clientX, y: event.clientY, born: performance.now() });
      if (ripples.length > 3) ripples.shift();
    };

    window.addEventListener("resize", resize);
    window.addEventListener("pointermove", onMove, { passive: true });
    window.addEventListener("pointerleave", onLeave);
    window.addEventListener("pointerdown", onDown, { passive: true });

    const draw = (now: number) => {
      ctx.clearRect(0, 0, w, h);
      const still = reducedRef.current;

      // Smoothly blend active gift accent into the web light.
      const [tr, tg, tb] = accentRgbRef.current;
      accentR += (tr - accentR) * 0.04;
      accentG += (tg - accentG) * 0.04;
      accentB += (tb - accentB) * 0.04;
      const rInt = Math.round(accentR);
      const gInt = Math.round(accentG);
      const bInt = Math.round(accentB);

      // Spring-damped cursor position + gentle velocity for organic silk sway.
      const prevX = curX;
      const prevY = curY;
      curX += (targetX - curX) * 0.13;
      curY += (targetY - curY) * 0.13;
      velX = velX * 0.82 + (curX - prevX) * 0.35;
      velY = velY * 0.82 + (curY - prevY) * 0.35;

      const targetIntensity = pointerActive && !still ? 1 : 0;
      intensity += (targetIntensity - intensity) * 0.075;

      // Subtle top atmospheric glow.
      const wash = ctx.createRadialGradient(w * 0.5, h * 0.18, 0, w * 0.5, h * 0.18, Math.max(w, h) * 0.56);
      wash.addColorStop(0, "rgba(10, 124, 255, 0.09)");
      wash.addColorStop(0.5, `rgba(${rInt}, ${gInt}, ${bInt}, 0.035)`);
      wash.addColorStop(1, "rgba(0, 0, 0, 0)");
      ctx.fillStyle = wash;
      ctx.fillRect(0, 0, w, h);

      // Soft volumetric halo behind the cursor silk web.
      const webRadius = w < 640 ? 195 : 275;
      if (intensity > 0.01) {
        const aura = ctx.createRadialGradient(curX, curY, 0, curX, curY, webRadius * 1.1);
        aura.addColorStop(0, `rgba(${rInt}, ${gInt}, ${bInt}, ${(0.085 * intensity).toFixed(3)})`);
        aura.addColorStop(0.45, `rgba(10, 124, 255, ${(0.035 * intensity).toFixed(3)})`);
        aura.addColorStop(1, "rgba(0, 0, 0, 0)");
        ctx.fillStyle = aura;
        ctx.fillRect(
          Math.max(0, curX - webRadius * 1.1),
          Math.max(0, curY - webRadius * 1.1),
          webRadius * 2.2,
          webRadius * 2.2,
        );
      }

      for (let k = ripples.length - 1; k >= 0; k--) {
        if (now - ripples[k].born > 900) ripples.splice(k, 1);
      }

      const peerRadius = w < 640 ? 96 : 124;
      const px = new Float32Array(count);
      const py = new Float32Array(count);
      const cursorDist = new Float32Array(count);
      const nearNodes: number[] = [];

      for (let i = 0; i < count; i++) {
        const n = nodes[i];
        if (!still) {
          n.x = (n.x + n.vx + 1) % 1;
          n.y = (n.y + n.vy + 1) % 1;
        }
        const x = n.x * w;
        const y = n.y * h;
        px[i] = x;
        py[i] = y;
        const d = Math.hypot(x - curX, y - curY);
        cursorDist[i] = d;
        if (intensity > 0.02 && d < webRadius) {
          nearNodes.push(i);
        }
      }

      // 1. Whisper-fine background starlight filaments across the viewport.
      ctx.lineWidth = 0.55;
      for (let i = 0; i < count; i++) {
        const xi = px[i];
        const yi = py[i];
        for (let j = i + 1; j < count; j++) {
          const dx = xi - px[j];
          if (dx > peerRadius || dx < -peerRadius) continue;
          const dy = yi - py[j];
          if (dy > peerRadius || dy < -peerRadius) continue;
          const dist = Math.hypot(dx, dy);
          if (dist < peerRadius) {
            const alpha = (1 - dist / peerRadius) * 0.055;
            if (alpha > 0.008) {
              ctx.strokeStyle = `rgba(122, 198, 255, ${alpha.toFixed(3)})`;
              ctx.beginPath();
              ctx.moveTo(xi, yi);
              ctx.lineTo(px[j], py[j]);
              ctx.stroke();
            }
          }
        }
      }

      // 2. Select up to 11 well-spaced radial spokes around the cursor to weave a true orb-web.
      nearNodes.sort((a, b) => cursorDist[a] - cursorDist[b]);
      const spokes = nearNodes
        .slice(0, Math.min(11, nearNodes.length))
        .sort((a, b) => Math.atan2(py[a] - curY, px[a] - curX) - Math.atan2(py[b] - curY, px[b] - curX));

      // Compute elastic-swayed anchor positions & radial silk spokes.
      const spokePts: { idx: number; x: number; y: number; dist: number; strength: number; angle: number }[] = [];
      for (let k = 0; k < spokes.length; k++) {
        const i = spokes[k];
        const d = cursorDist[i];
        const strength = (1 - d / webRadius) * intensity;
        const angle = Math.atan2(py[i] - curY, px[i] - curX);
        spokePts.push({ idx: i, x: px[i], y: py[i], dist: d, strength, angle });
      }

      // 2a. Ultra-subtle holographic silk cell fill inside the inner web ring.
      if (spokePts.length >= 3 && intensity > 0.04) {
        ctx.beginPath();
        for (let k = 0; k < spokePts.length; k++) {
          const p = spokePts[k];
          const rx = curX + (p.x - curX) * 0.62;
          const ry = curY + (p.y - curY) * 0.62;
          if (k === 0) ctx.moveTo(rx, ry);
          else ctx.lineTo(rx, ry);
        }
        ctx.closePath();
        ctx.fillStyle = `rgba(${rInt}, ${gInt}, ${bInt}, ${(0.024 * intensity).toFixed(3)})`;
        ctx.fill();
      }

      // 2b. Concentric curved orb-weaver silk rings (3 organic Bézier sag rings between adjacent spokes).
      const ringFractions = [0.28, 0.56, 0.84];
      if (spokePts.length >= 3 && intensity > 0.03) {
        for (let rIdx = 0; rIdx < ringFractions.length; rIdx++) {
          const frac = ringFractions[rIdx];
          const ringAlphaBase = (rIdx === 1 ? 0.34 : rIdx === 0 ? 0.24 : 0.2) * intensity;
          for (let k = 0; k < spokePts.length; k++) {
            const a = spokePts[k];
            const b = spokePts[(k + 1) % spokePts.length];
            let delta = b.angle - a.angle;
            if (delta < 0) delta += Math.PI * 2;
            // Only connect adjacent spokes that aren't too wide apart so the web stays organic.
            if (delta > Math.PI * 0.92) continue;

            const ax = curX + (a.x - curX) * frac;
            const ay = curY + (a.y - curY) * frac;
            const bx = curX + (b.x - curX) * frac;
            const by = curY + (b.y - curY) * frac;

            // Control point bows delicately inward toward the cursor hub + responds to silk velocity sway.
            const midX = (ax + bx) * 0.5;
            const midY = (ay + by) * 0.5;
            const sag = 0.84;
            const cx = curX + (midX - curX) * sag - velX * (1.2 + frac * 1.6);
            const cy = curY + (midY - curY) * sag - velY * (1.2 + frac * 1.6);

            const pairStrength = Math.min(a.strength, b.strength);
            const alpha = ringAlphaBase * (0.35 + pairStrength * 0.85);
            ctx.strokeStyle = `rgba(${rInt}, ${gInt}, ${bInt}, ${alpha.toFixed(3)})`;
            ctx.lineWidth = rIdx === 1 ? 0.72 : 0.55;
            ctx.beginPath();
            ctx.moveTo(ax, ay);
            ctx.quadraticCurveTo(cx, cy, bx, by);
            ctx.stroke();

            // Tiny luminous dewdrop shimmer at ring-spoke intersections.
            if (rIdx === 1 && pairStrength > 0.22) {
              ctx.fillStyle = `rgba(218, 240, 255, ${(pairStrength * 0.55).toFixed(3)})`;
              ctx.beginPath();
              ctx.arc(ax, ay, 1.05, 0, Math.PI * 2);
              ctx.fill();
            }
          }
        }
      }

      // 2c. Hair-fine curved radial silk spokes + gliding light sparks.
      for (let k = 0; k < spokePts.length; k++) {
        const p = spokePts[k];
        const grad = ctx.createLinearGradient(curX, curY, p.x, p.y);
        grad.addColorStop(0, `rgba(${rInt}, ${gInt}, ${bInt}, ${(p.strength * 0.62).toFixed(3)})`);
        grad.addColorStop(0.55, `rgba(122, 198, 255, ${(p.strength * 0.36).toFixed(3)})`);
        grad.addColorStop(1, `rgba(224, 242, 254, ${(p.strength * 0.68).toFixed(3)})`);

        // Slight silky bend along each spoke from pointer velocity.
        const midX = (curX + p.x) * 0.5 - velX * 1.4;
        const midY = (curY + p.y) * 0.5 - velY * 1.4;

        ctx.strokeStyle = grad;
        ctx.lineWidth = 0.62 + p.strength * 0.45;
        ctx.beginPath();
        ctx.moveTo(curX, curY);
        ctx.quadraticCurveTo(midX, midY, p.x, p.y);
        ctx.stroke();

        // Gliding light spark moving smoothly along the quadratic silk thread.
        if (!still && p.dist > 55) {
          const u = (now * 0.00042 + nodes[p.idx].phase) % 1;
          const inv = 1 - u;
          const sx = inv * inv * curX + 2 * inv * u * midX + u * u * p.x;
          const sy = inv * inv * curY + 2 * inv * u * midY + u * u * p.y;
          ctx.fillStyle = `rgba(240, 249, 255, ${(p.strength * 0.85 * Math.sin(u * Math.PI)).toFixed(3)})`;
          ctx.beginPath();
          ctx.arc(sx, sy, 1.35, 0, Math.PI * 2);
          ctx.fill();
        }
      }

      // 3. Weightless, strictly unique, always-upright editorial labels along the silk web.
      const usedLabels = new Set<string>();
      const placedLabels: { x: number; y: number }[] = [];
      ctx.font = '500 10px "Manrope Variable", system-ui, sans-serif';
      ctx.textBaseline = "middle";

      for (let k = 0; k < spokePts.length; k++) {
        const p = spokePts[k];
        if (p.dist < 62 || placedLabels.length >= 6) continue;
        const rawLabel = nodes[p.idx].label;
        if (usedLabels.has(rawLabel)) continue;

        // Place neatly along the outer third of each silk strand, nudged slightly off-axis so it breathes.
        const onLeft = p.x < curX;
        const lx = curX + (p.x - curX) * 0.72 + (onLeft ? -10 : 10);
        const ly = curY + (p.y - curY) * 0.72;

        let collides = false;
        for (const prev of placedLabels) {
          if (Math.hypot(lx - prev.x, ly - prev.y) < 58) {
            collides = true;
            break;
          }
        }
        if (collides) continue;

        usedLabels.add(rawLabel);
        placedLabels.push({ x: lx, y: ly });

        const labelAlpha = Math.min(0.86, p.strength * 1.15);
        const dotX = curX + (p.x - curX) * 0.72;
        const dotY = curY + (p.y - curY) * 0.72;

        // Delicate micro-anchor diamond on the silk strand.
        ctx.fillStyle = `rgba(${rInt}, ${gInt}, ${bInt}, ${(labelAlpha * 0.95).toFixed(3)})`;
        ctx.beginPath();
        ctx.arc(dotX, dotY, 1.8, 0, Math.PI * 2);
        ctx.fill();

        // Crisp, featherlight upright text — zero heavy borders or rotated capsules.
        ctx.save();
        ctx.textAlign = onLeft ? "right" : "left";
        ctx.shadowColor = `rgba(${rInt}, ${gInt}, ${bInt}, ${(labelAlpha * 0.55).toFixed(3)})`;
        ctx.shadowBlur = 10;
        ctx.fillStyle = `rgba(226, 240, 255, ${labelAlpha.toFixed(3)})`;
        ctx.fillText(rawLabel.toUpperCase().split("").join("\u200A"), lx, ly);
        ctx.restore();
      }

      // 4. Constellation star nodes.
      for (let i = 0; i < count; i++) {
        const x = px[i];
        const y = py[i];
        const d = cursorDist[i];
        const near = intensity > 0.02 && d < webRadius;
        const boost = near ? (1 - d / webRadius) * intensity : 0;

        if (boost > 0.14) {
          ctx.fillStyle = `rgba(${rInt}, ${gInt}, ${bInt}, ${(boost * 0.24).toFixed(3)})`;
          ctx.beginPath();
          ctx.arc(x, y, nodes[i].r + 4.2 * boost, 0, Math.PI * 2);
          ctx.fill();
        }

        const alpha = near
          ? 0.42 + boost * 0.55
          : 0.22 + (still ? 0 : 0.1 * Math.sin(now * 0.0015 + nodes[i].phase));
        ctx.fillStyle = near
          ? `rgba(232, 245, 255, ${alpha.toFixed(3)})`
          : `rgba(122, 198, 255, ${alpha.toFixed(3)})`;
        ctx.beginPath();
        ctx.arc(x, y, nodes[i].r + boost * 1.05, 0, Math.PI * 2);
        ctx.fill();
      }

      // 5. Delicate click ripple.
      for (const rip of ripples) {
        const age = (now - rip.born) / 900;
        const radius = 10 + age * 260;
        const alpha = (1 - age) * (1 - age) * 0.36;
        ctx.strokeStyle = `rgba(${rInt}, ${gInt}, ${bInt}, ${alpha.toFixed(3)})`;
        ctx.lineWidth = 0.9;
        ctx.beginPath();
        ctx.arc(rip.x, rip.y, radius, 0, Math.PI * 2);
        ctx.stroke();
      }

      // 6. Precision featherlight silk origin point at the cursor.
      if (intensity > 0.02) {
        ctx.strokeStyle = `rgba(${rInt}, ${gInt}, ${bInt}, ${(0.28 * intensity).toFixed(3)})`;
        ctx.lineWidth = 0.8;
        ctx.beginPath();
        ctx.arc(curX, curY, 6.5, 0, Math.PI * 2);
        ctx.stroke();

        ctx.fillStyle = `rgba(240, 249, 255, ${(0.85 * intensity).toFixed(3)})`;
        ctx.beginPath();
        ctx.arc(curX, curY, 1.6, 0, Math.PI * 2);
        ctx.fill();
      }

      raf = window.requestAnimationFrame(draw);
    };

    raf = window.requestAnimationFrame(draw);

    return () => {
      window.cancelAnimationFrame(raf);
      window.removeEventListener("resize", resize);
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerleave", onLeave);
      window.removeEventListener("pointerdown", onDown);
    };
  }, []);

  const handleStageMove = (event: React.PointerEvent<HTMLDivElement>) => {
    if (reduced || !stageRef.current) return;
    const rect = stageRef.current.getBoundingClientRect();
    const rotY = (event.clientX - rect.left - rect.width / 2) / 36;
    const rotX = (rect.top + rect.height / 2 - event.clientY) / 36;
    stageRef.current.style.transform = `perspective(960px) rotateY(${rotY}deg) rotateX(${rotX}deg)`;
  };

  const handleStageLeave = () => {
    if (stageRef.current) stageRef.current.style.transform = "";
  };

  const handleCardMove = (event: React.PointerEvent<HTMLElement>) => {
    const el = event.currentTarget;
    const rect = el.getBoundingClientRect();
    el.style.setProperty("--mx", `${event.clientX - rect.left}px`);
    el.style.setProperty("--my", `${event.clientY - rect.top}px`);
  };

  const handleFooterMove = (event: React.PointerEvent<HTMLElement>) => {
    const el = event.currentTarget;
    const rect = el.getBoundingClientRect();
    el.style.setProperty("--fx", `${event.clientX - rect.left}px`);
    el.style.setProperty("--fy", `${event.clientY - rect.top}px`);
    const wordmark = el.querySelector<HTMLElement>(".radar-wordmark-wrap");
    if (wordmark) {
      const wr = wordmark.getBoundingClientRect();
      wordmark.style.setProperty("--wx", `${event.clientX - wr.left}px`);
      wordmark.style.setProperty("--wy", `${event.clientY - wr.top}px`);
    }
  };

  const scrollToTop = () => {
    window.scrollTo({ top: 0, behavior: reduced ? "auto" : "smooth" });
  };

  return (
    <div
      ref={rootRef}
      className="landing radar-landing"
      style={{ "--gift-accent": gift.accent } as CSSProperties}
    >
      {/* Scroll progress indicator */}
      <div
        className="radar-progress"
        style={{ transform: `scaleX(${progress})` }}
        aria-hidden="true"
      />

      {/* Precision Optical Field ambient & cursor canvas */}
      <canvas ref={canvasRef} className="radar-sky" aria-hidden="true" />

      <div className="radar-shell">
        {/* Floating pill navigation */}
        <header className="radar-header-wrap">
          <div className="radar-w">
            <nav className="radar-nav" aria-label="Primary">
              <Link href="/" className="brand" aria-label="Falcn home">
                <span className="brand-mark" aria-hidden="true" />
                falc<span>n</span>
              </Link>
              <div className="radar-nav-links">
                <Link href="/" aria-current="page">Home</Link>
                <Link href="/docs" prefetch={false}>Docs</Link>
                <Link href="/collections" prefetch={false}>Explore</Link>
                <Link className="radar-btn radar-nav-signin" href="/login" prefetch={false}>
                  <GitHubIcon width="16" height="16" />
                  <span>Sign in</span>
                </Link>
              </div>
            </nav>
          </div>
        </header>

        <main id="main-content">
          {/* Centered Monumental Editorial Hero */}
          <section className="radar-w radar-hero" aria-labelledby="radar-hero-title">
            <h1 id="radar-hero-title" className="radar-title">
              <span className="sr-only">FALCN — </span>
              <span className="radar-line">
                Sharp eyes on <em>Telegram</em>
              </span>
              <span className="radar-line radar-line-2">collectibles.</span>
            </h1>
            <p className="radar-lead">
              Inspect collectible gifts, usernames and +888 numbers with exact saved listings,
              trait breakdowns, owner wallets and recorded history, in one workspace or through
              a single OpenAPI 3.1 API.
            </p>
            <div className="radar-cta-row">
              <Link className="radar-btn radar-btn-primary" href="/collections" prefetch={false}>
                Explore gifts <Icon name="arrow" width="18" height="18" />
              </Link>
              <Link className="radar-btn" href="/docs" prefetch={false}>
                Read API docs
              </Link>
            </div>
          </section>

          {/* Interactive Radar Lens + Orbiting Gifts Stage */}
          <section id="explore" className="radar-w radar-explore" aria-label="Interactive gift radar">
            <div
              ref={stageRef}
              className="radar-stage"
              onPointerMove={handleStageMove}
              onPointerLeave={handleStageLeave}
            >
              <div className="radar-glow" aria-hidden="true" />
              <div className="radar-ticks" aria-hidden="true" />
              <div className="radar-sweep" aria-hidden="true" />
              <div className="radar-ring radar-ring-outer" aria-hidden="true" />
              <div className="radar-ring radar-ring-mid" aria-hidden="true" />
              <div className="radar-arc" aria-hidden="true" />
              <div className="radar-crosshair" aria-hidden="true" />

              {/* Central floating radar lens with LIVE animated Telegram Lottie gift */}
              <div className="radar-lens">
                <div className={switching ? "radar-lens-inner is-switching" : "radar-lens-inner"}>
                  <GiftAnimation key={index} index={index} paused={reduced} />
                </div>
                <div className="radar-scan" aria-hidden="true" />
              </div>

              {/* 5 Orbiting Gift Chips */}
              <div className="radar-orbit" role="group" aria-label="Orbiting featured gifts">
                {gifts.map((item, n) => {
                  const angle = (n / gifts.length) * Math.PI * 2 - Math.PI / 2;
                  const left = `${50 + 46 * Math.cos(angle)}%`;
                  const top = `${50 + 46 * Math.sin(angle)}%`;
                  const active = n === index;
                  return (
                    <div key={item.giftId} className="radar-seat" style={{ left, top }}>
                      <button
                        type="button"
                        className="radar-chip"
                        aria-label={`${item.name} — ${item.model}`}
                        aria-pressed={active}
                        onClick={() => selectGift(n)}
                      >
                        <GiftPoster index={n} />
                      </button>
                    </div>
                  );
                })}
              </div>
            </div>

            <div className="radar-caption" aria-live="polite">
              <div className="radar-caption-name">{gift.name}</div>
              <div className="radar-caption-sub">
                Model: {gift.model} <span className="radar-caption-id mono">· #{gift.giftId}</span>
              </div>
            </div>

            <div className="radar-dots" role="tablist" aria-label="Select featured gift">
              {gifts.map((item, n) => (
                <button
                  key={item.giftId}
                  type="button"
                  role="tab"
                  aria-selected={n === index}
                  aria-label={item.name}
                  className={n === index ? "radar-dot-btn is-active" : "radar-dot-btn"}
                  onClick={() => selectGift(n)}
                />
              ))}
            </div>

            <p className="radar-note">
              Hosted sticker previews for design exploration, not live market prices.
            </p>
          </section>

          {/* Infinite Kinetic Ticker Tape with soft edge fade */}
          <div className="radar-tape-wrap" aria-label="Platform capabilities">
            <div className="radar-tape">
              {[0, 1].map((copy) => (
                <div key={copy} className="radar-tape-track" aria-hidden={copy === 1}>
                  {tickerItems.map((item) => (
                    <span
                      key={`${copy}-${item.label}`}
                      className={item.accent ? "radar-tape-accent" : undefined}
                    >
                      {item.label}
                      <i className="radar-tape-sep" aria-hidden="true" />
                    </span>
                  ))}
                </div>
              ))}
            </div>
          </div>

          {/* 3 Scroll-Revealing Feature Cards with cursor specular sheen */}
          <section className="radar-w radar-grid radar-features" aria-label="Core guarantees">
            <article
              className="radar-card rv"
              style={{ "--rv-delay": "0ms" } as CSSProperties}
              onPointerMove={handleCardMove}
            >
              <div className="radar-demo mono" aria-hidden="true">
                <div className="radar-demo-line">
                  <span className="radar-demo-key">&quot;amount&quot;</span>: &quot;17.289000000&quot;
                </div>
                <span className="radar-bar" />
              </div>
              <h2>Exact decimal money</h2>
              <p>Stars and GRAM are kept as strings, never rounded.</p>
            </article>

            <article
              className="radar-card rv"
              style={{ "--rv-delay": "110ms" } as CSSProperties}
              onPointerMove={handleCardMove}
            >
              <div className="radar-demo" aria-hidden="true">
                <span className="radar-bar" style={{ width: "80%" }} />
                <span className="radar-bar" style={{ width: "55%", animationDelay: ".4s" }} />
                <span className="radar-bar" style={{ width: "68%", animationDelay: ".8s" }} />
              </div>
              <h2>Privacy by design</h2>
              <p>No senders, gift messages or auction bidders.</p>
            </article>

            <article
              className="radar-card rv"
              style={{ "--rv-delay": "220ms" } as CSSProperties}
              onPointerMove={handleCardMove}
            >
              <div className="radar-demo mono" aria-hidden="true">
                <div className="radar-demo-line">
                  <span className="radar-demo-key">&quot;value&quot;</span>:{" "}
                  <span className="radar-blink">null</span>
                </div>
                <div className="radar-demo-sub">is_stale: false</div>
              </div>
              <h2>Honest unknowns</h2>
              <p>Missing values stay null; stale data is labeled.</p>
            </article>
          </section>

          {/* Animated API Section */}
          <section id="api" className="radar-w radar-api rv" aria-labelledby="radar-api-title">
            <div className="radar-api-copy">
              <h2 id="radar-api-title">
                One API.<br />Every collectible.
              </h2>
              <p>
                The same data as the workspace — gifts, collectible usernames and +888 numbers —
                described by OpenAPI 3.1.
              </p>
              <div className="radar-api-actions">
                <Link className="radar-btn radar-btn-primary" href="/docs" prefetch={false}>
                  Read API docs <Icon name="arrow" width="18" height="18" />
                </Link>
              </div>
            </div>

            <div
              className="radar-card radar-code-card"
              aria-label="Illustrative API response"
              onPointerMove={handleCardMove}
            >
              <div className="radar-code-head mono" aria-hidden="true">
                <span className="radar-code-dots">
                  <i /><i /><i />
                </span>
                <span className="radar-code-path">GET /v1/items/{gift.slugPrefix}-1</span>
                <span className="radar-code-spec">OpenAPI 3.1</span>
              </div>
              <div className="radar-code mono">
                <div className="radar-code-comment">// illustrative response shape</div>
                <div style={{ animationDelay: ".4s" }}>{"{"}</div>
                <div style={{ animationDelay: ".8s" }}>
                  {"  "}&quot;collection&quot;: <span className="radar-code-str">&quot;{gift.name}&quot;</span>,
                </div>
                <div style={{ animationDelay: "1.2s" }}>
                  {"  "}&quot;model&quot;: <span className="radar-code-str">&quot;{gift.model}&quot;</span>,
                </div>
                <div style={{ animationDelay: "1.6s" }}>
                  {"  "}&quot;price&quot;: <span className="radar-code-null">null</span>
                </div>
                <div style={{ animationDelay: "2.0s" }}>{"}"}</div>
              </div>
            </div>
          </section>
        </main>

        <footer className="radar-footer" onPointerMove={handleFooterMove}>
          <div className="radar-footer-horizon" aria-hidden="true" />
          <div className="radar-footer-glint" aria-hidden="true" />
          <div className="radar-footer-spot" aria-hidden="true" />

          <div className="radar-w radar-footer-top">
            <div className="radar-footer-brand">
              <Link href="/" className="brand" aria-label="Falcn home">
                <span className="brand-mark" aria-hidden="true" />
                falc<span>n</span>
              </Link>
              <p className="radar-footer-tagline">
                Sharp eyes on Telegram collectibles. Exact saved listings, trait breakdowns and
                recorded history — built API-first on OpenAPI 3.1.
              </p>
              <div className="radar-footer-actions">
                <Link className="radar-btn radar-footer-signin" href="/login" prefetch={false}>
                  <GitHubIcon width="16" height="16" />
                  <span>Sign in with GitHub</span>
                </Link>
              </div>
            </div>

            <nav className="radar-footer-cols" aria-label="Footer">
              <div className="radar-footer-col">
                <h3>Explore</h3>
                <Link href="/collections" prefetch={false}>Collections</Link>
                <Link href="/search" prefetch={false}>Trait search</Link>
                <Link href="/compare" prefetch={false}>Compare gifts</Link>
                <Link href="/lookup" prefetch={false}>Batch lookup</Link>
              </div>
              <div className="radar-footer-col">
                <h3>Markets</h3>
                <Link href="/collections" prefetch={false}>Telegram gifts</Link>
                <Link href="/usernames" prefetch={false}>Usernames</Link>
                <Link href="/numbers" prefetch={false}>+888 numbers</Link>
              </div>
              <div className="radar-footer-col">
                <h3>Developers</h3>
                <Link href="/docs" prefetch={false}>API docs</Link>
                <Link href="/developers" prefetch={false}>Schema explorer</Link>
                <Link href="/coverage" prefetch={false}>Coverage</Link>
                <Link href="/status" prefetch={false} className="radar-footer-status">
                  <span className="radar-status-dot" aria-hidden="true" />
                  <span>Status</span>
                </Link>
              </div>
            </nav>
          </div>

          <div className="radar-w radar-footer-stage" aria-hidden="true">
            <div className="radar-wordmark-wrap">
              <span className="radar-wordmark radar-wordmark-base">FALCN</span>
              <span className="radar-wordmark radar-wordmark-glow">FALCN</span>
            </div>
          </div>

          <div className="radar-w radar-footer-bottom">
            <p className="radar-footer-legal">
              Independent explorer · Not affiliated with or endorsed by Telegram.
            </p>
            <div className="radar-footer-meta">
              <span className="mono">EXACT MONEY</span>
              <span className="radar-footer-sep" aria-hidden="true" />
              <span className="mono">ZERO PRIVATE IDS</span>
              <button
                type="button"
                className="radar-top-btn"
                onClick={scrollToTop}
                aria-label="Back to top"
              >
                Top <span aria-hidden="true">↑</span>
              </button>
            </div>
          </div>
        </footer>
      </div>
    </div>
  );
}
