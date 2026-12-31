"use client";

import { useState } from "react";

export default function GitHubAvatar({ name, image }: { name: string; image?: string | null }) {
  const [failedImage, setFailedImage] = useState<string>();
  if (!image || failedImage === image) return name.slice(0, 2).toUpperCase();

  return (
    <img
      src={image}
      alt=""
      referrerPolicy="no-referrer"
      // The server-rendered image can fail before React attaches onError.
      ref={(img) => {
        if (img?.complete && img.naturalWidth === 0) setFailedImage(image);
      }}
      onError={() => setFailedImage(image)}
      style={{ width: "100%", height: "100%", borderRadius: "50%", objectFit: "cover" }}
    />
  );
}
