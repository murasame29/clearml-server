import { useState } from 'react';
import { copyText } from './embed';
import { fileName, mediaKind, type DebugSampleRef } from './debugMedia';
import { toast } from './toast';
import './graphs.css';
import { fireAndForget } from '../../lib/async';

type Props = { sample: DebugSampleRef; label?: string; onClick: () => void; onEmbed?: (sample: DebugSampleRef) => void };

/** Debug sample tile with hover toolbar (official DebugImageSnippetComponent). */
export function DebugSnippet({ sample, label, onClick, onEmbed }: Props) {
  const [error, setError] = useState(false);
  const [loading, setLoading] = useState(true);
  const kind = mediaKind(sample.url);
  const embedButton = onEmbed ? (
    <div className="clickable-icon" title="Copy embed code" data-id="copyToReportButton" onClick={(event) => { event.stopPropagation(); onEmbed(sample); }}><i className="al-icon al-ico-code sm" /></div>
  ) : null;

  if (error) {
    return (
      <div className="gr-snippet item-snippet error" data-id="snippetError">
        <div className="error-box">
          <i className="al-icon al-ico-alert-outline xl" />
          <div>Unable to load {kind === 'player' ? 'media' : 'image'}</div>
          <small className="ellipsis" title={sample.url}>{fileName(sample.url)}</small>
          <button type="button" className="gr-link" onClick={() => window.open(sample.url, '_blank')}>Open in a new tab</button>
        </div>
      </div>
    );
  }

  return (
    <div className={`gr-snippet item-snippet${loading ? ' loading' : ''}`} data-id="debugSnippet" onClick={onClick}>
      {kind === 'image' ? (
        <div className="image" data-id="imageContainer">
          <img className={loading ? 'loading' : ''} src={sample.url} alt={sample.url} data-id="sourceImage" onLoad={() => setLoading(false)} onError={() => setError(true)} />
          <div className="toolbar top">{embedButton}</div>
        </div>
      ) : kind === 'player' ? (
        <div className="player" data-id="videoContainer">
          <video src={sample.url} preload="metadata" onLoadedMetadata={() => setLoading(false)} onError={() => setError(true)} />
          <div className="toolbar top">{embedButton}</div>
        </div>
      ) : (
        <div className="html-snippet">
          <div className={`html-wrap${loading ? ' loading' : ''}`}>
            <iframe className="html-viewer" data-id="htmlViewer" width={400} height={400} referrerPolicy="origin-when-cross-origin" sandbox="allow-scripts allow-popups allow-storage-access-by-user-activation" src={sample.url} title={sample.variant} onLoad={() => setLoading(false)} />
          </div>
          <div className="toolbar">
            {embedButton}
            <div className="clickable-icon" title="Copy URL" data-id="CopyURLButton" onClick={(event) => { event.stopPropagation(); fireAndForget(async () => { await copyText(sample.url); toast('Path copied to clipboard'); }); }}><i className="al-icon al-ico-copy-to-clipboard sm" /></div>
            <div className="clickable-icon" title="Open URL in a new Tab" data-id="openURLInNewTab" onClick={(event) => { event.stopPropagation(); window.open(sample.url, '_blank'); }}><i className="al-icon al-ico-export sm" /></div>
          </div>
        </div>
      )}
      {!loading ? <div className="image-var ellipsis" title={sample.variant}>{label ?? sample.variant}</div> : null}
    </div>
  );
}
