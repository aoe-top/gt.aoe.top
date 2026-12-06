import { ArrowLeft, Download, ExternalLink } from "lucide-react";
import { Link, useParams } from "react-router-dom";
import { External, links } from "../components/Layout";
import { Meta } from "../components/Meta";
import { Status } from "../components/Status";
import { bytes, date, useWork } from "../lib/api";

export function Downloads() {
  const { slug = "" } = useParams();
  const query = useWork(slug);
  if (query.isPending)
    return (
      <div className="container page">
        <Status loading />
      </div>
    );
  if (query.isError)
    return (
      <div className="container page">
        <Link className="back-link" to="/downloads">
          <ArrowLeft size={16} />
          返回下载中心
        </Link>
        <Status error={query.error} retry={() => void query.refetch()} />
      </div>
    );
  const { work, releases } = query.data;
  const latest = releases[0];
  return (
    <div className="container page download-page">
      <Meta
        title={`${work.title} 修改器下载 - GlossTrainer`}
        description={`下载 ${work.title} 内置修改器，查阅已发布版本与更新说明。`}
        image={work.cover}
      />
      <Link className="back-link" to={`/works/${work.slug}`}>
        <ArrowLeft size={16} />
        返回作品详细页
      </Link>
      <section className="download-summary">
        <img
          className="download-cover"
          src={work.cover}
          alt={`${work.title} 修改器封面`}
        />
        <div className="download-info">
          <div className="badges">
            <span className="badge blue">{work.category}</span>
            {latest && (
              <span className="badge mono">{latest.version} 最新版</span>
            )}
          </div>
          <h1>
            {work.title}
            <br />
            内置修改器
          </h1>
          <p className="muted">
            文件大小：
            <span className="mono">
              {bytes(latest?.sizeBytes || work.sizeBytes)}
            </span>
            <br />
            更新日期：
            <span className="mono">
              {date(latest?.publishedAt || work.updatedAt)}
            </span>
          </p>
        </div>
        <div className="stack-actions">
          {latest ? (
            <a href={`/api/downloads/${latest.id}`} className="button primary">
              <Download size={17} />
              下载最新版
            </a>
          ) : (
            <span className="muted">暂无可下载版本</span>
          )}
          <External className="button" href={`${links.github}/releases`}>
            <ExternalLink size={16} />
            项目发布页
          </External>
        </div>
      </section>
      <section className="release-section">
        <h2>历史版本</h2>
        <p className="muted">根据你的游戏版本，选择对应的已发布版本。</p>
        {releases.length ? (
          <div className="table-wrap">
            <table className="releases">
              <thead>
                <tr>
                  <th>版本</th>
                  <th>发布日期</th>
                  <th>大小</th>
                  <th>更新说明</th>
                  <th>下载地址</th>
                </tr>
              </thead>
              <tbody>
                {releases.map((release, index) => (
                  <tr key={release.id}>
                    <td data-label="版本">
                      <div className="release-version">
                        <span className="mono">{release.version}</span>
                        {index === 0 && (
                          <span className="badge blue">最新</span>
                        )}
                      </div>
                    </td>
                    <td data-label="发布日期" className="mono">
                      {date(release.publishedAt)}
                    </td>
                    <td data-label="大小" className="mono">
                      {bytes(release.sizeBytes)}
                    </td>
                    <td data-label="更新说明" className="release-notes">
                      {release.notes || "此版本未提供更新说明。"}
                    </td>
                    <td data-label="下载地址">
                      <a
                        className="text-link"
                        href={`/api/downloads/${release.id}`}
                        aria-label={`下载 ${release.version}`}
                      >
                        <Download size={16} />
                        下载
                      </a>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <Status empty />
        )}
      </section>
    </div>
  );
}
