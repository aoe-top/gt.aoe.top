import { useEffect, useState } from "react";
import { ChevronLeft, ChevronRight, Pause, Play } from "lucide-react";

export function Gallery({
  images,
  title,
}: {
  images: string[];
  title: string;
}) {
  const [index, setIndex] = useState(0);
  const [paused, setPaused] = useState(false);
  const [hover, setHover] = useState(false);
  useEffect(() => {
    setIndex(0);
  }, [title]);
  useEffect(() => {
    if (
      paused ||
      hover ||
      images.length < 2 ||
      matchMedia("(prefers-reduced-motion: reduce)").matches
    )
      return;
    const timer = window.setInterval(
      () => setIndex((i) => (i + 1) % images.length),
      5000,
    );
    return () => window.clearInterval(timer);
  }, [images.length, paused, hover]);
  const step = (by: number) =>
    setIndex((i) => (i + by + images.length) % images.length);
  return (
    <div
      className="gallery"
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
      onFocus={() => setHover(true)}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) setHover(false);
      }}
    >
      <div className="gallery-stage">
        <img
          src={images[index]}
          alt={`${title} ${index === 0 ? "封面" : `图集 ${index}`}`}
        />
        {images.length > 1 && (
          <>
            <button
              className="icon-button gallery-prev"
              title="上一张"
              aria-label="上一张"
              onClick={() => step(-1)}
            >
              <ChevronLeft size={20} />
            </button>
            <button
              className="icon-button gallery-next"
              title="下一张"
              aria-label="下一张"
              onClick={() => step(1)}
            >
              <ChevronRight size={20} />
            </button>
          </>
        )}
      </div>
      <div className="gallery-caption">
        <span>
          {index === 0 ? "封面" : "图集"}：{title}
        </span>
        <span className="gallery-controls">
          <span className="mono" aria-live="polite">
            {index + 1} / {images.length}
          </span>
          {images.length > 1 && (
            <button
              className="plain-icon"
              title={paused ? "播放轮播" : "暂停轮播"}
              aria-label={paused ? "播放轮播" : "暂停轮播"}
              onClick={() => setPaused(!paused)}
            >
              {paused ? <Play size={14} /> : <Pause size={14} />}
            </button>
          )}
        </span>
      </div>
      {images.length > 1 && (
        <div className="gallery-thumbnails">
          {images.map((image, i) => (
            <button
              className={i === index ? "current" : ""}
              key={`${image}-${i}`}
              onClick={() => setIndex(i)}
              aria-label={`查看第 ${i + 1} 张图片`}
              aria-pressed={i === index}
            >
              <img src={image} alt="" loading="lazy" />
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
