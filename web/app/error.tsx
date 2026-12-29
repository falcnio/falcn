"use client";
import { Icon } from "@/components/Icons";
export default function ErrorPage({ reset }: { error: Error & { digest?: string }; reset: () => void }) {
  return <main id="main-content" className="public-content marketing-width"><div className="error-state"><Icon name="activity" /><div><h1 className="text-xl font-semibold">This view hit a snag.</h1><p>Your data hasn’t been changed. Reload this view to try again.</p><button type="button" onClick={reset} className="button button-primary button-sm">Try again</button></div></div></main>;
}
