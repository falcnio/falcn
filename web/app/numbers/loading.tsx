import { TableSkeleton } from "@/components/Skeleton";
export default function Loading() {
  return (
    <div aria-busy="true">
      <TableSkeleton />
    </div>
  );
}
