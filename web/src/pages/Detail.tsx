import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Download, ThumbsUp } from "lucide-react";
import { Link, useParams } from "react-router-dom";
import { Gallery } from "../components/Gallery";
import { Meta } from "../components/Meta";
import { Status } from "../components/Status";
import {
  bytes,
  date,
  likeWork,
  number,
  useWork,
  type Detail as DetailData,
} from "../lib/api";

export function Detail() {
  const { slug = "" } = useParams();
  const query = useWork(slug);
  const client = useQueryClient();
  const like = useMutation({
    mutationFn: () => likeWork(slug),
    onSuccess: (result) => {
      client.setQueryData<DetailData>(["work", slug], (old) =>
        old
          ? {
              ...old,
              liked: result.liked,
              work: { ...old.work, likes: result.likes },
            }
          : old,
      );
      void client.invalidateQueries({ queryKey: ["works"] });
    },
  });
  if (query.isPending)
    return (
      <div className="container page">
        <Status loading />
      </div>
    );
  if (query.isError)
    return (
      <div className="container page">
        <Meta
          title="作品暂不可用 - GlossTrainer"
          description="这件作品暂不可用，请返回作品列表。"
        />
        <Link className="back-link" to="/works">
          <ArrowLeft size={16} />
          返回作品列表
        </Link>
        <Status error={query.error} retry={() => void query.refetch()} />
      </div>
    );
  const { work, liked } = query.data;
  const images = [
    ...new Set([work.cover, ...(work.gallery || [])].filter(Boolean)),
  ];
  return (
    <div className="container page detail-page">
      <Meta
        title={`${work.title} 内置修改器 - GlossTrainer`}
        description={work.summary}
        image={work.cover}
      />
      <Link className="back-link" to="/works">
        <ArrowLeft size={16} />
        返回作品列表
      </Link>
      <section className="detail-grid">
        <Gallery images={images} title={work.title} />
        <div className="detail-info">
          <div className="badges">
            <span className="badge blue">{work.category}</span>
            <span className="badge mono">{work.version}</span>
          </div>
          <div>
            <h1 title={`${work.title} 内置修改器`}>{work.title} 内置修改器</h1>
            <p className="muted">
              {work.englishTitle}
              {work.englishTitle && work.platform ? " · " : ""}
              {work.platform}
            </p>
          </div>
          <dl className="stats">
            <div>
              <dt>浏览量</dt>
              <dd>{number(work.views)}</dd>
            </div>
            <div>
              <dt>下载量</dt>
              <dd>{number(work.downloads)}</dd>
            </div>
            <div>
              <dt>版本</dt>
              <dd>{work.version || "未提供"}</dd>
            </div>
            <div>
              <dt>大小</dt>
              <dd>{bytes(work.sizeBytes)}</dd>
            </div>
          </dl>
          <div className="detail-actions">
            <Link className="button primary" to={`/downloads/${work.slug}`}>
              <Download size={17} />
              下载
            </Link>
            <button
              className={`button ${liked ? "liked" : ""}`}
              onClick={() => like.mutate()}
              disabled={like.isPending || liked}
            >
              <ThumbsUp size={17} fill={liked ? "currentColor" : "none"} />
              {like.isPending ? "正在点赞…" : liked ? "已点赞" : "点赞"} (
              {number(work.likes)})
            </button>
            {like.isError && (
              <p role="alert" className="error-text">
                {like.error.message}
              </p>
            )}
          </div>
        </div>
      </section>
      <section className="readme-section">
        <article className="readme">
          <div className="readme-heading">
            <h2>详细介绍</h2>
            <span className="badge mono">README.md</span>
          </div>
          <h3>功能简介</h3>
          <div className="prose">
            {work.description
              .split("\n")
              .filter(Boolean)
              .map((line, i) => (
                <p key={i}>{line}</p>
              ))}
          </div>
          {work.features?.length > 0 && (
            <ul>
              {work.features.map((feature, i) => (
                <li key={i}>{feature}</li>
              ))}
            </ul>
          )}
          <hr />
          <h3>使用说明</h3>
          {work.instructions?.length ? (
            <ol>
              {work.instructions.map((step, i) => (
                <li key={i}>{step}</li>
              ))}
            </ol>
          ) : (
            <p>
              请查看下载包内附带的说明文件，确认与你的游戏版本兼容后再安装。
            </p>
          )}
          <blockquote>
            建议在使用修改器前备份本地存档。仅用于单机离线游戏，请勿在联网或竞技模式中使用。
          </blockquote>
          <p className="updated muted">最后更新：{date(work.updatedAt)}</p>
        </article>
      </section>
    </div>
  );
}
