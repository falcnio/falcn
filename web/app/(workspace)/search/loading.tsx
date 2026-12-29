import { PageSkeleton } from "@/components/Skeleton";
export default function Loading() {
  return (
    <div aria-busy="true">
      <PageSkeleton wide />
    </div>
  );
}
