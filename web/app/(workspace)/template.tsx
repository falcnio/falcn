// A template remounts on navigation, so each page gets its entrance.
export default function WorkspaceTemplate({ children }: { children: React.ReactNode }) {
  return <div className="page-in">{children}</div>;
}
