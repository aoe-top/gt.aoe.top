import { Download, ExternalLink, PlusCircle, Search, X } from "lucide-react";
import { Link, useSearchParams } from "react-router-dom";
import { Meta } from "../components/Meta";
import { Status } from "../components/Status";
import { WorkCard } from "../components/WorkCard";
import { bytes, useWorks, type Work } from "../lib/api";
import { External, links } from "../components/Layout";

export function Works({ downloads = false }: { downloads?: boolean }) {
  const query = useWorks();
  const [params, setParams] = useSearchParams();
  const search = params.get("q") || "";
  const category = params.get("category") || "all";
  const update = (key: string, value: string) => {
    const next = new URLSearchParams(params);
    if (!value || value === "all") next.delete(key);
    else next.set(key, value);
    setParams(next, { replace: true });
  };
  const works = query.data?.works || [];
  const categories = [...new Set(works.map((w) => w.category).filter(Boolean))];
  const visible = works.filter(
    (w) =>
      (category === "all" || w.category === category) &&
      `${w.title} ${w.englishTitle} ${w.summary}`
        .toLocaleLowerCase()
        .includes(search.trim().toLocaleLowerCase()),
  );
  const title = downloads ? "下载中心" : "作品列表";
  return (
    <div className="container page">
      <Meta
        title={`${title} - GlossTrainer 游戏内置修改器`}
        description={
          downloads
            ? "下载 GlossTrainer 已发布的游戏内置修改器，查阅版本与更新说明。"
            : "浏览 GlossTrainer 游戏修改器作品，按游戏名称搜索和分类筛选。"
        }
      />
      <div className="page-heading list-heading">
        <div>
          <h1>{title}</h1>
          <p>
            {downloads
              ? "选择游戏，获取最新版本与历史更新。"
              : `共 ${works.length} 件已发布作品，找到更自在的玩法。`}
          </p>
        </div>
        {!downloads && (
          <External className="button primary" href={links.request}>
            <PlusCircle size={17} />
            申请制作修改器
          </External>
        )}
      </div>
      {downloads && (
        <section className="download-project">
          <div>
            <span className="badge blue">开源项目</span>
            <h2>GlossTrainer</h2>
            <p>查看项目源码与已发布内容。各游戏修改器请在下方选择对应游戏。</p>
          </div>
          <External className="button" href={`${links.github}/releases`}>
            <ExternalLink size={17} />
            项目发布页
          </External>
        </section>
      )}
      <div className="filter-bar">
        <div className="search-field">
          <Search size={19} />
          <input
            id="work-search"
            aria-label="搜索游戏或作品"
            type="search"
            placeholder="搜索游戏名称或关键词…"
            value={search}
            onChange={(e) => update("q", e.target.value)}
          />
          {search && (
            <button
              className="clear-search"
              title="清除搜索"
              aria-label="清除搜索"
              onClick={() => update("q", "")}
            >
              <X size={16} />
            </button>
          )}
        </div>
        <span className="result-count">共 {visible.length} 件作品</span>
      </div>
      <div className="filters" aria-label="作品分类">
        <button
          className={`filter-chip ${category === "all" ? "selected" : ""}`}
          onClick={() => update("category", "all")}
          aria-pressed={category === "all"}
        >
          全部作品
        </button>
        {categories.map((cat) => (
          <button
            className={`filter-chip ${category === cat ? "selected" : ""}`}
            aria-pressed={category === cat}
            onClick={() => update("category", cat)}
            key={cat}
          >
            {cat}
          </button>
        ))}
      </div>
      {query.isPending ? (
        <Status loading />
      ) : query.isError ? (
        <Status error={query.error} retry={() => void query.refetch()} />
      ) : visible.length ? (
        downloads ? (
          <section className="download-list-section">
            <h2>各游戏修改器下载</h2>
            <DownloadList works={visible} />
          </section>
        ) : (
          <div className="work-grid">
            {visible.map((work) => (
              <WorkCard work={work} key={work.slug} />
            ))}
          </div>
        )
      ) : (
        <>
          <Status empty />
          <div className="empty-action">
            <button className="button" onClick={() => setParams({})}>
              查看全部作品
            </button>
          </div>
        </>
      )}
    </div>
  );
}

function DownloadList({ works }: { works: Work[] }) {
  return (
    <div className="compact-download-list">
      {works.map((work) => (
        <div className="compact-download" key={work.slug}>
          <div>
            <Link to={`/works/${work.slug}`}>
              <h3>{work.title}</h3>
            </Link>
            <span className="mono">
              {work.version} · {bytes(work.sizeBytes)}
            </span>
          </div>
          <Link
            className="button primary"
            to={`/downloads/${work.slug}`}
            aria-label={`下载 ${work.title}`}
          >
            <Download size={16} />
            下载
          </Link>
        </div>
      ))}
    </div>
  );
}
