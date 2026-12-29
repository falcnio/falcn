"use client";
import { useFormStatus } from "react-dom";
import { GitHubIcon, Icon } from "@/components/Icons";
export default function GitHubSubmit() {
  const { pending } = useFormStatus();
  return <button className="button button-primary login-submit" disabled={pending}><GitHubIcon />{pending ? "Connecting to GitHub…" : "Continue with GitHub"}<Icon name="arrow" width="17" /></button>;
}
