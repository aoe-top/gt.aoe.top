import { ArrowRight } from "lucide-react";
import { Link } from "react-router-dom";
import { bytes, type Work } from "../lib/api";

export function WorkCard({
  work,
  download = false,
}: {
  work: Work;
  download?: boolean;
}) {
  return (
    <Link
      className="work-card"
      to={`/${download ? "downloads" : "works"}/${work.slug}`}
    >
      <img
        className="work-cover"
        src={work.cover}
        alt={`${work.title} 修改器封面`}
        loading="lazy"
      />
      <div className="card-body">
        <div className="card-title">
          <h2>{work.title}</h2>
          <span className="mono">{work.version}</span>
        </div>
        <p>{work.summary}</p>
        <div className="card-bottom">
          <span>
            {work.category} · {bytes(work.sizeBytes)}
          </span>
          <span className="text-primary">
            {download ? "前往下载" : "查看详情"}
            <ArrowRight size={13} />
          </span>
        </div>
      </div>
    </Link>
  );
}
