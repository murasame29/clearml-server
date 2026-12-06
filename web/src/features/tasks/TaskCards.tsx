import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { Popover } from './ColumnFilter';
import { Checkbox, StatusLabel, TagList, timeAgo } from './TaskCells';
import { isDevelopment, type SortField, type TaskCol, type TaskRow } from './model';

type Props = {
  rows: TaskRow[];
  cols: TaskCol[];
  loading: boolean;
  hasMore: boolean;
  checked: string[];
  selectedId?: string;
  activeRowId?: string | null;
  collapsed: boolean;
  sort: SortField[];
  onLoadMore: () => void;
  onChecked: (ids: string[]) => void;
  onCardClick: (task: TaskRow) => void;
  onCardContextMenu: (task: TaskRow, event: React.MouseEvent) => void;
  onToggleCollapsed: () => void;
  onSort: (field: string, shift: boolean) => void;
  empty: ReactNode;
  filterSlot?: ReactNode;
};

const SORT_ICON = { 1: 'al-ico-sort-on-up', '-1': 'al-ico-sort-on-down' } as const;

function SortedBy({ cols, sort, onSort }: Pick<Props, 'cols' | 'sort' | 'onSort'>) {
  const [anchor, setAnchor] = useState<DOMRect | null>(null);
  const sortable = cols.filter((col) => col.sortable && !col.hidden);
  if (sortable.length === 0) return null;
  const active = sort[0] && cols.find((col) => col.id === sort[0].field);
  return (
    <>
      <button type="button" className="tk-cards__sorted" data-id="sortedByFilter" onClick={(event) => setAnchor(anchor ? null : event.currentTarget.getBoundingClientRect())}>
        <span className="tk-cards__sorted-label">SORTED BY </span>
        <span className="tk-cards__sorted-value">{active?.header ?? 'UPDATED'}</span>
        <span className="al-icon al-ico-dropdown-arrow sm" />
      </button>
      {anchor ? (
        <Popover anchorRect={anchor} onClose={() => setAnchor(null)}>
          {sortable.map((col) => {
            const current = sort.find((item) => item.field === col.id);
            return (
              <button type="button" key={col.id} className="tk-menu__item" onClick={() => { onSort(col.id, false); setAnchor(null); }}>
                <span className="tk-menu__text">{col.header}</span>
                {current ? <span className={`al-icon ${SORT_ICON[current.order === 1 ? 1 : '-1']} sm tk-cards__sort-icon`} /> : null}
              </button>
            );
          })}
        </Popover>
      ) : null}
    </>
  );
}

function Card({ task, props }: { task: TaskRow; props: Props }) {
  const { checked, selectedId, activeRowId, collapsed, onChecked, onCardClick, onCardContextMenu } = props;
  const isChecked = checked.includes(task.id);
  const tags = task.tags ?? [];
  const typeKey = (task.type ?? 'training').replace(/_/g, '-');
  return (
    <div
      className={`tk-card${selectedId === task.id ? ' selected' : ''}${isChecked ? ' checked' : ''}${activeRowId === task.id ? ' context-active' : ''}${collapsed ? ' collapsed' : ''}`}
      data-id="cardPanel"
      data-row-link="true"
      onClick={() => onCardClick(task)}
      onContextMenu={(event) => { event.preventDefault(); onCardContextMenu(task, event); }}
    >
      <div className="tk-card__cbx">
        <Checkbox checked={isChecked} disabled={!task.company} onChange={(value) => onChecked(value ? [...checked, task.id] : checked.filter((id) => id !== task.id))} testId="Select Task" />
      </div>
      <div className="tk-card__type"><span className={`al-icon al-ico-type-${typeKey} sm`} /></div>
      <div className="tk-card__name">
        <div className="tk-card__name-container">
          <div className={`tk-card__title${isDevelopment(task) ? ' italic' : ''}`} title={task.name}>{task.name}</div>
          {task.system_tags?.includes('shared') ? <span className="al-icon al-ico-link sm ms-2" /> : null}
        </div>
        <div className="tk-card__right">
          {collapsed && tags.length > 0 ? (
            <div className="tk-card__mini-tags">
              {tags.slice(0, 10).map((tag) => <span className="tk-card__mini-tag" key={tag} title={tag} />)}
              {tags.length > 10 ? <span>+{tags.length - 10}</span> : null}
            </div>
          ) : null}
          <StatusLabel status={task.status} progress={task.runtime?.progress} showLabel={!collapsed} />
        </div>
      </div>
      {!collapsed && (tags.length > 0 || (task.system_tags ?? []).length > 0) ? <div className="tk-card__tags"><TagList tags={tags} systemTags={task.system_tags} /></div> : null}
      {!collapsed ? (
        <div className="tk-card__data">
          <span className="tk-ellipsis">Updated {timeAgo(task.last_update)}<span className="tk-card__dot">●</span>Created by {task.user?.name || 'Unknown User'}</span>
          {task.last_iteration ? <span>{task.last_iteration} Iterations</span> : null}
        </div>
      ) : null}
    </div>
  );
}

/** Tasks shown as cards next to the detail panel. */
export function TaskCards(props: Props) {
  const { rows, cols, loading, hasMore, checked, collapsed, sort, onLoadMore, onChecked, onToggleCollapsed, onSort, empty, filterSlot } = props;
  const containerRef = useRef<HTMLDivElement>(null);
  const maybeLoadMore = useCallback(() => {
    const el = containerRef.current;
    if (!el || loading || !hasMore) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 200) onLoadMore();
  }, [hasMore, loading, onLoadMore]);
  useEffect(() => { maybeLoadMore(); }, [rows.length, maybeLoadMore]);
  const selectable = rows.filter((row) => row.company);
  const loadedChecked = rows.filter((row) => checked.includes(row.id)).length;
  const all = rows.length > 0 && loadedChecked === rows.length;
  const some = loadedChecked > 0 && !all;
  return (
    <div className="tk-cards">
      <div className="tk-cards__header">
        <Checkbox checked={all} indeterminate={some} testId="Select All Loaded Tasks" onChange={() => onChecked(all || some ? [] : selectable.map((row) => row.id))} />
        <div className="tk-cards__title tk-ellipsis" data-id="tableHeader">TASKS LIST</div>
        <span className={`tk-cards__collapse al-icon al-ico-compact-view sm-md${collapsed ? ' active' : ''}`} data-id="collapseButton" onClick={onToggleCollapsed} />
        <div className="tk-cards__actions"><SortedBy cols={cols} sort={sort} onSort={onSort} />{filterSlot}</div>
      </div>
      <div className="tk-cards__list" ref={containerRef} onScroll={maybeLoadMore}>
        {rows.map((task) => <Card key={task.id} task={task} props={props} />)}
        {loading ? <div className="tk-loading-more"><span className="spinner" /></div> : null}
        {!loading && rows.length === 0 ? <div className="tk-no-data tk-no-data--centered">{empty}</div> : null}
      </div>
    </div>
  );
}
