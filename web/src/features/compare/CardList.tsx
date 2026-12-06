import { useState, type ReactNode } from 'react';
import { Link } from 'react-router-dom';
import { routes } from '../../lib/routes';
import { LIMITED_VIEW_LIMIT } from './data';
import { IconButton, IdBadge, StatusLabel, TagList, showToast, Icon } from './parts';

export type CardTask = {
  id: string;
  name: string;
  status?: string;
  last_iteration?: number;
  last_update?: string;
  project?: { id?: string; name?: string };
  tags?: string[];
  system_tags?: string[];
};

/** Card body with a compared task's status, project and update time. */
export function GeneralData({ task }: { task: CardTask }) {
  const archived = task.system_tags?.includes('archived');
  return (
    <div className="cmp-general-data">
      <header>
        <div className="project ellipsis">{task.project?.name}</div>
        <div className="d-flex">
          <div className="experiment-name" title={task.name}>
            <Link to={`${routes.task(task.id, task.project?.id ?? '*')}${archived ? '?archive=true' : ''}`}>{task.name}</Link>
          </div>
          <IdBadge id={task.id} onCopied={() => showToast('Copied to clipboard')} />
        </div>
      </header>
      <TagList tags={task.tags} />
      <div className="general-info">
        <StatusLabel status={task.status} />
        {task.last_iteration !== undefined ? (
          <>
            <span className="dot" />
            <span className="flex-shrink-0">{task.last_iteration.toLocaleString('en-US')} iterations</span>
          </>
        ) : null}
        <span className="dot" />
        <span className="flex-shrink-1" title={task.last_update}>Last updated {agoText(task.last_update)}</span>
      </div>
    </div>
  );
}

/** "x minutes ago" text of a timestamp. */
export function agoText(value?: string): string {
  if (!value) return 'N/A';
  const date = new Date(value.endsWith('Z') || /[+-]\d\d:\d\d$/.test(value) ? value : `${value}Z`);
  const seconds = Math.round(Math.abs(Date.now() - date.getTime()) / 1000);
  const minutes = Math.round(seconds / 60);
  const hours = Math.round(minutes / 60);
  const days = Math.round(hours / 24);
  const months = Math.round(days / 30.416);
  const years = Math.round(days / 365);
  if (seconds <= 45) return 'a few seconds ago';
  if (seconds <= 90) return 'a minute ago';
  if (minutes <= 45) return `${minutes} minutes ago`;
  if (minutes <= 90) return 'an hour ago';
  if (hours <= 22) return `${hours} hours ago`;
  if (hours <= 36) return 'a day ago';
  if (days <= 25) return `${days} days ago`;
  if (days <= 45) return 'a month ago';
  if (days <= 345) return `${months} months ago`;
  if (days <= 545) return 'a year ago';
  return `${years} years ago`;
}

/** Header cards of the compared tasks; they can be reordered by drag. */
export function CompareCardList({
  tasks, totalIds, onChange, children, className = '', header,
}: {
  tasks: CardTask[];
  totalIds: number;
  onChange: (ids: string[]) => void;
  children: (task: CardTask, index: number) => ReactNode;
  className?: string;
  header?: (task: CardTask, index: number) => ReactNode;
}) {
  const [hovered, setHovered] = useState<number | null>(null);
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [dragging, setDragging] = useState<number | null>(null);
  const ids = tasks.map((task) => task.id);
  const move = (from: number, to: number) => {
    if (from === to) return;
    const rest = ids.toSpliced(from, 1);
    onChange(rest.toSpliced(to, 0, ids[from]));
  };

  return (
    <div className={`cmp-card-list ${className}`} id="experiment-details-container">
      {tasks.map((task, index) => {
        const isCollapsed = collapsed[task.id];
        return (
          <div
            key={task.id}
            className={`cmp-drawer${isCollapsed ? ' collapsed' : ''}${index > 0 ? ' on-hover' : ''}`}
            onMouseEnter={() => setHovered(index)}
            onMouseLeave={() => setHovered(null)}
            onDragOver={(event) => { if (dragging !== null) event.preventDefault(); }}
            onDrop={() => { if (dragging !== null) move(dragging, index); setDragging(null); }}
          >
            {!isCollapsed ? (
              <div className="content-container">
                <div className={`cmp-card${index === 0 || hovered === index ? ' bordered' : ''}`}>
                  <div className="card-header-area">
                    <div className="actions-container">
                      <div className={`actions${hovered === index ? '' : ' invisible'}`}>
                        <button
                          type="button"
                          className={`cmp-icon-button drag${tasks.length === 1 ? ' invisible' : ''}`}
                          title="Click and drag to reposition the task"
                          draggable
                          onDragStart={() => setDragging(index)}
                          onDragEnd={() => setDragging(null)}
                        >
                          <Icon name="drag" />
                        </button>
                        {index > 0 ? <IconButton icon="arrow-from-right" small title="Set as baseline" onClick={() => move(index, 0)} /> : null}
                        {tasks.length > 1 ? <IconButton icon="trash" small title="Remove from comparison" onClick={() => onChange(ids.filter((id) => id !== task.id))} /> : null}
                      </div>
                    </div>
                    {header ? header(task, index) : <GeneralData task={task} />}
                  </div>
                  <div className="card-body">{children(task, index)}</div>
                </div>
              </div>
            ) : (
              <div className="collapsed-label" title={task.name}>{task.name}</div>
            )}
            <div className="c-drawer-toggle">
              <button type="button" className="drawer-toggle" onClick={() => setCollapsed((state) => ({ ...state, [task.id]: !state[task.id] }))} title={isCollapsed ? 'Expand' : 'Collapse'}>
                <Icon name={isCollapsed ? 'next' : 'previous'} />
              </button>
            </div>
          </div>
        );
      })}
      {totalIds > LIMITED_VIEW_LIMIT ? (
        <div className="limit-message-container">
          <div className="limit-message">
            <Icon name="info-circle" className="mb-2" />Only the first {LIMITED_VIEW_LIMIT} tasks are available for this view...
          </div>
        </div>
      ) : null}
    </div>
  );
}
