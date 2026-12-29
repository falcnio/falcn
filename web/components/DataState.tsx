"use client";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useTransition } from "react";
import { Icon } from "@/components/Icons";

export default function DataState({ status = 503, title, message }: { status?: number; title?: string; message?: string }) {
  const router = useRouter();
  const [pending, startTransition] = useTransition();
  const sessionExpired = status === 401 || status === 403;
  const expired = status === 400 || status === 410;
  return <div className="error-state" role="status"><Icon name={sessionExpired ? "shield" : "activity"} /><div>
    <h2>{title ?? (sessionExpired ? "Your session needs attention" : expired ? "This view needs a fresh start" : "We couldn’t load this view")}</h2>
    <p>{message ?? (sessionExpired ? "Sign in again to continue exploring your workspace." : expired ? "The saved cursor or filters are no longer valid. Open this view again without the cursor, or adjust your filters." : "The data service may be busy or disconnected. Your filters are still here. Try again, or check the service status for more context.")}</p>
    <div className="flex flex-wrap gap-3">{sessionExpired ? <Link href="/login" className="button button-primary button-sm">Sign in again</Link> : <button type="button" className="button button-primary button-sm" disabled={pending} onClick={() => startTransition(() => router.refresh())}>{pending ? "Trying again…" : "Try again"}<Icon name="arrow" width="15" /></button>}<Link href="/status" className="button button-ghost button-sm">Service status</Link></div>
  </div></div>;
}
