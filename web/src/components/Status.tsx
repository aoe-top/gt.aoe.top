import { AlertCircle, RotateCw, SearchX } from "lucide-react";

export function Status({
  error,
  retry,
  empty,
  loading,
}: {
  error?: Error | null;
  retry?: () => void;
  empty?: boolean;
  loading?: boolean;
}) {
  if (loading)
    return (
      <div className="loading-grid" aria-busy="true" aria-label="正在加载作品">
        {[1, 2, 3].map((i) => (
          <div className="skeleton" key={i}>
            <div />
            <p />
            <p />
          </div>
        ))}
      </div>
    );
  return (
    <div className="status" role={error ? "alert" : "status"}>
      {error ? <AlertCircle size={32} /> : <SearchX size={32} />}
      <h2>
        {error ? error.message : empty ? "没有找到匹配的作品" : "暂无作品"}
      </h2>
      {retry && (
        <button className="button" onClick={retry}>
          <RotateCw size={16} />
          重新加载
        </button>
      )}
    </div>
  );
}
