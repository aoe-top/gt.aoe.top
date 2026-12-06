import { useEffect } from "react";
import { useLocation } from "react-router-dom";

// Capture the configured public origin before client navigation changes it.
function publicOrigin() {
  const canonical = document.head.querySelector<HTMLLinkElement>(
    'link[rel="canonical"]',
  );
  try {
    const url = new URL(canonical?.href || window.location.origin);
    if (url.protocol === "https:" || url.protocol === "http:")
      return url.origin;
  } catch {
    /* Use this origin during local development. */
  }
  return window.location.origin;
}
const origin = publicOrigin();

function setMeta(key: string, content: string, property = false) {
  const attribute = property ? "property" : "name";
  let node = document.head.querySelector<HTMLMetaElement>(
    `meta[${attribute}="${key}"]`,
  );
  if (!node) {
    node = document.createElement("meta");
    node.setAttribute(attribute, key);
    document.head.appendChild(node);
  }
  node.content = content;
}

export function Meta({
  title,
  description,
  image,
}: {
  title: string;
  description: string;
  image?: string;
}) {
  const { pathname } = useLocation();
  useEffect(() => {
    document.title = title;
    const canonical = new URL(pathname, origin).href;
    const preview = new URL(image || "/images/hero.jpg", origin).href;
    setMeta("description", description);
    setMeta("og:title", title, true);
    setMeta("og:description", description, true);
    setMeta("og:url", canonical, true);
    setMeta("og:image", preview, true);
    setMeta("og:type", "website", true);
    setMeta("og:site_name", "GlossTrainer", true);
    setMeta("og:locale", "zh_CN", true);
    setMeta("twitter:card", "summary_large_image");
    setMeta("twitter:title", title);
    setMeta("twitter:description", description);
    setMeta("twitter:image", preview);
    let link = document.head.querySelector<HTMLLinkElement>(
      'link[rel="canonical"]',
    );
    if (!link) {
      link = document.createElement("link");
      link.rel = "canonical";
      document.head.appendChild(link);
    }
    link.href = canonical;
  }, [title, description, image, pathname]);
  return null;
}
