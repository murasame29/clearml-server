import { createContext, useContext } from 'react';

export type TaskDetailContextValue = {
  minimized: boolean;
  /** Navbar slot (right side) that tabs can portal their toolbar buttons into. */
  navExtra: HTMLElement | null;
  /** URL prefix of the open task, e.g. /projects/:p/tasks/:id (maximized: .../output). */
  basePath: string;
};

export const TaskDetailContext = createContext<TaskDetailContextValue>({ minimized: true, navExtra: null, basePath: '' });

/** Returns the task detail context. */
export const useTaskDetailContext = () => useContext(TaskDetailContext);
