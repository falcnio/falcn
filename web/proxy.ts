import { NextResponse, type NextRequest, type NextFetchEvent } from "next/server";
import { auth } from "@/auth";
import { authConfigured, safeReturnTo } from "@/lib/auth-settings";

function login(request: NextRequest) {
  const url = new URL("/login", request.url);
  url.searchParams.set("next", request.nextUrl.pathname + request.nextUrl.search);
  const response = NextResponse.redirect(url);
  response.headers.set("Cache-Control", "private, no-store");
  return response;
}

const authenticated = auth((request, _event: NextFetchEvent) => {
  if (request.nextUrl.pathname === "/login") {
    if (!request.auth?.user) return NextResponse.next();
    const response = NextResponse.redirect(new URL(safeReturnTo(request.nextUrl.searchParams.get("next") ?? request.nextUrl.searchParams.get("callbackUrl")), request.url));
    response.headers.set("Cache-Control", "private, no-store");
    return response;
  }
  return request.auth?.user ? NextResponse.next() : login(request);
});

export function proxy(request: NextRequest, event: NextFetchEvent) {
  if (!authConfigured()) return request.nextUrl.pathname === "/login" ? NextResponse.next() : login(request);
  return authenticated(request, event);
}

export const config = {
  matcher: ["/login", "/collections/:path*", "/items/:path*", "/search/:path*", "/lookup/:path*", "/compare/:path*", "/usernames/:path*", "/numbers/:path*", "/developers/:path*", "/account/:path*"],
};
