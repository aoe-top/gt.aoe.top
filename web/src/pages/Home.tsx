import {
  ArrowRight,
  Download,
  Heart,
  PlusCircle,
  UserRound,
} from "lucide-react";
import { Link } from "react-router-dom";
import { External, links } from "../components/Layout";
import { Meta } from "../components/Meta";
import { Status } from "../components/Status";
import { WorkCard } from "../components/WorkCard";
import { useSiteProfile, useWorks } from "../lib/api";

export function Home() {
  const query = useWorks();
  const profile = useSiteProfile();
  return (
    <>
      <Meta
        title="GlossTrainer 游戏内置修改器 - 官方网站"
        description={profile.data?.heroDescription || "浏览 GlossTrainer 游戏内置修改器、作品介绍和版本下载。"}
        image={profile.data?.heroImage}
      />
      <section className="hero" id="hero">
        <div className="container hero-grid">
          <div className="hero-copy">
            <div className="badges">
              <span className="badge blue">开源免费</span>
              <span className="badge">轻量无广告</span>
            </div>
            <h1>
              GlossTrainer
              <br />
              游戏内置修改器
            </h1>
            <p aria-busy={profile.isPending}>
              {profile.data?.heroDescription ||
                (profile.isPending
                  ? "正在加载介绍…"
                  : "为单机游戏打造的现代内置修改器。")}
            </p>
            {profile.isError && (
              <p className="error-text" role="alert">
                站点介绍暂时无法加载。
                <button
                  className="text-button"
                  onClick={() => void profile.refetch()}
                >
                  重试
                </button>
              </p>
            )}
            <div className="hero-actions">
              <Link className="button primary" to="/works">
                <Download size={18} />
                浏览并下载作品
              </Link>
              <External className="button" href={links.request}>
                申请制作修改器
              </External>
              <External className="button" href={links.sponsor}>
                <Heart size={17} />
                赞助
              </External>
            </div>
          </div>
          <img
            className="hero-image"
            src={profile.data?.heroImage || "/images/hero.jpg"}
            alt="GlossTrainer 游戏内置悬浮控制面板预览"
            fetchPriority="high"
          />
        </div>
      </section>
      <section className="section" id="latest-works">
        <div className="container">
          <div className="section-heading">
            <h2>最新作品</h2>
            <Link className="text-link" to="/works">
              查看全部作品
              <ArrowRight size={17} />
            </Link>
          </div>
          {query.isPending ? (
            <Status loading />
          ) : query.isError ? (
            <Status error={query.error} retry={() => void query.refetch()} />
          ) : query.data.works.length ? (
            <div className="work-grid home-works">
              {query.data.works.slice(0, 4).map((work) => (
                <WorkCard work={work} key={work.slug} />
              ))}
            </div>
          ) : (
            <Status />
          )}
        </div>
      </section>
      <section className="section author-section" id="author">
        <div className="container author-grid">
          <div className="author-identity">
            <img
              src={profile.data?.authorAvatar || "/images/author.webp"}
              width="96"
              height="96"
              alt="作者小莫头像"
              loading="lazy"
            />
            <h2>{profile.data?.authorName || "小莫"}</h2>
            <span className="badge blue">GlossTrainer 作者</span>
          </div>
          <div className="author-copy">
            <h3>关于作者</h3>
            <p aria-busy={profile.isPending}>
              {profile.data?.authorBio ||
                (profile.isPending
                  ? "正在加载作者介绍…"
                  : "作者介绍暂时无法加载，请稍后重试。")}
            </p>
            <div className="actions">
              <External className="button" href={links.author}>
                <UserRound size={17} />
                作者首页 (aoe.top)
              </External>
              <External className="button primary" href={links.request}>
                <PlusCircle size={17} />
                申请制作修改器
              </External>
            </div>
          </div>
        </div>
      </section>
    </>
  );
}
