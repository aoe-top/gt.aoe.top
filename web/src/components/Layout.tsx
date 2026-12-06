import { useEffect, useRef, useState } from "react";
import { Link, NavLink, Outlet, useLocation } from "react-router-dom";
import { Code2, Menu, Moon, Sun, X } from "lucide-react";

export const links = {
  github: "https://github.com/GlossMod/GlossTrainer",
  author: "https://www.aoe.top",
  request: "https://www.glossmod.com/offers/1",
  sponsor: "https://sponsor.aoe.top/",
};
export function External({
  href,
  children,
  className = "",
}: {
  href: string;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <a
      className={className}
      href={href}
      target="_blank"
      rel="noopener noreferrer"
    >
      {children}
    </a>
  );
}
export function Layout() {
  const [dark, setDark] = useState(
    document.documentElement.classList.contains("dark"),
  );
  const [open, setOpen] = useState(false);
  const location = useLocation();
  const previousPath = useRef(location.pathname);
  useEffect(() => {
    setOpen(false);
    if (location.hash) {
      const frame = requestAnimationFrame(() =>
        document
          .getElementById(location.hash.slice(1))
          ?.scrollIntoView({ behavior: "smooth" }),
      );
      previousPath.current = location.pathname;
      return () => cancelAnimationFrame(frame);
    }
    if (previousPath.current !== location.pathname) window.scrollTo(0, 0);
    previousPath.current = location.pathname;
  }, [location.pathname, location.hash]);

  const toggle = () => {
    const next = !dark;
    setDark(next);
    document.documentElement.classList.toggle("dark", next);
    try {
      localStorage.setItem("glosstrainer-theme", next ? "dark" : "light");
    } catch {
      /* Storage may be unavailable in private browsing. */
    }
  };
  const nav = (
    <>
      <NavLink to="/" end>
        首页
      </NavLink>
      <NavLink to="/works">作品列表</NavLink>
      <NavLink to="/downloads">下载中心</NavLink>
      <Link to="/#author">作者介绍</Link>
    </>
  );
  return (
    <div className="site-shell">
      <a className="skip-link" href="#main-content">
        跳转到内容
      </a>
      <header className="site-header">
        <div className="container header-row">
          <Link className="brand" to="/" aria-label="GlossTrainer 首页">
            <img src="/images/gt-mark.svg" width={36} height={36} alt="" />
            <span>
              <strong>GlossTrainer</strong>
              <small>游戏内置修改器</small>
            </span>
          </Link>
          <nav className="desktop-nav" aria-label="主导航">
            {nav}
          </nav>
          <div className="header-actions">
            <External href={links.github} className="button github">
              <Code2 size={17} />
              GitHub
            </External>
            <button
              className="icon-button theme-toggle"
              title={dark ? "切换亮色主题" : "切换暗色主题"}
              aria-label={dark ? "切换亮色主题" : "切换暗色主题"}
              onClick={toggle}
            >
              {dark ? <Sun size={19} /> : <Moon size={19} />}
            </button>
            <button
              className="icon-button menu-toggle"
              title={open ? "关闭菜单" : "打开菜单"}
              aria-label={open ? "关闭菜单" : "打开菜单"}
              aria-expanded={open}
              aria-controls="mobile-navigation"
              onClick={() => setOpen(!open)}
            >
              {open ? <X size={20} /> : <Menu size={20} />}
            </button>
          </div>
        </div>
        {open && (
          <nav
            id="mobile-navigation"
            className="mobile-nav container"
            aria-label="移动端导航"
          >
            {nav}
            <External href={links.github}>GitHub</External>
          </nav>
        )}
      </header>
      <main id="main-content">
        <Outlet />
      </main>
      <footer className="site-footer">
        <div className="container footer-row">
          <div>
            <strong>GlossTrainer 游戏内置修改器</strong>
            <p>© {new Date().getFullYear()} GlossTrainer · 小莫 版权所有</p>
          </div>
          <nav aria-label="页脚链接">
            <External href={links.github}>GitHub 地址</External>
            <External href={links.author}>作者首页</External>
            <External href={links.request}>申请制作修改器</External>
            <External href={`${links.github}/issues`}>反馈问题</External>
          </nav>
        </div>
      </footer>
    </div>
  );
}
