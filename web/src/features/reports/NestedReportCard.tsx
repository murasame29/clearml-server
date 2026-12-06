import { useState } from 'react';
import { Link } from 'react-router-dom';
import { shortName, type ProjectRow } from '../projects/api';
import '../projects/projects.css';

function Counter({ label, value, variant }: { label: string; value: number | string; variant: string }) {
  return (
    <div className="counter-container">
      <div className={`circle-counter ${variant}`}><div className="counter">{value}</div></div>
      <div className="counter-label">{label}</div>
    </div>
  );
}

/** Project card on the nested reports page. */
export function NestedReportCard({ project, to, onOpen, onOpenSub }: {
  project: ProjectRow;
  to: string;
  onOpen: (project: ProjectRow, hasSubProjects: boolean) => void;
  onOpenSub: (id: string, name: string) => void;
}) {
  const [tab, setTab] = useState<1 | 2>(1);
  const subs = (project.sub_projects ?? [])
    .map((sub) => (typeof sub === 'string' ? { id: sub, name: sub } : { id: sub.id, name: sub.name ?? sub.id }))
    .filter((sub) => !sub.name.includes('.reports') && !sub.name.includes('.pipelines') && !sub.name.includes('.datasets'));
  const stats = project.stats?.active;
  const published = stats?.status_count?.published ?? 0;
  const example = !project.company?.id;
  return (
    <Link
      className="project-card"
      to={to}
      data-id="projectCard"
      onClick={(event) => { event.preventDefault(); onOpen(project, subs.length > 0); }}
    >
      <div className="folder-tab" onClick={(event) => { if (subs.length > 0) { event.preventDefault(); event.stopPropagation(); } }}>
        <div className={`first-tab-parts${subs.length ? '' : ' hide-second-tab'}`} onClick={() => setTab(1)}>
          <svg width="64" height="20" viewBox="0 0 64 20" aria-hidden="true">
            {subs.length ? <path className={`project-tab ${tab === 2 ? 'first-tab' : 'second-tab-fill'}`} d="M30.06,0H64V20H30.06C29.93,19.78,30.06,11.93,30.06,0Z" /> : null}
            <path className="project-tab" d="M35.61,0H6A6,6,0,0,0,0,6V20H60C44.82,12.36,49.37,0,35.61,0Z" />
            {tab === 2 ? <path className="project-tab second-tab-fill" d="M64,0V20H30C45.18,12.36,40.63,0,54.39,0Z" /> : null}
          </svg>
        </div>
        {subs.length ? (
          <>
            <div className={`second-tab text${tab === 2 ? ' active' : ''}`} onClick={() => setTab(2)}>{subs.length} sub projects</div>
            <div className={`second-tab${tab === 2 ? ' active' : ''}`} onClick={() => setTab(2)}>
              <svg width="28" height="20" viewBox="0 0 28 20" aria-hidden="true"><path className="project-tab" d="M3.61,0C17.37,0,12.82,12.36,28,20H0V0Z" /></svg>
            </div>
          </>
        ) : null}
      </div>
      <div className="card-container is-folder">
        {tab === 2 ? (
          <div className="tab-container second-tab-container">
            <div className="sub-projects-list" onClick={(event) => { event.preventDefault(); event.stopPropagation(); }}>
              {subs.map((sub) => (
                <a key={sub.id} href={`/reports/${sub.id}/projects`} title={sub.name} onClick={(event) => { event.preventDefault(); event.stopPropagation(); onOpenSub(sub.id, sub.name); }}>
                  <span className="sub-path double-width">{sub.name.replace(`${project.name}/`, '')}</span>
                </a>
              ))}
            </div>
          </div>
        ) : (
          <div className="tab-container first-tab-container is-folder">
            <header>
              <div>
                <div className="card-name">
                  <span className="project-name" title={project.basename}>{project.basename || shortName(project.name)}</span>
                  {project.system_tags?.includes('default') ? <span className="project-tag">Sample</span> : null}
                </div>
              </div>
            </header>
            <div className="line" />
            <div className="card-body">
              <div className="project-card__stats-row">
                <Counter label="REPORTS" value={stats?.total_tasks ?? 0} variant="empty" />
                <Counter label="PUBLISHED" value={published} variant={published === 0 ? 'empty' : 'published'} />
              </div>
            </div>
            <footer>
              <div className="d-flex-center"><div className="footer-title" /></div>
              {example ? <div className="ribbon"><div className="txt">EXAMPLE</div></div> : null}
            </footer>
          </div>
        )}
      </div>
    </Link>
  );
}
