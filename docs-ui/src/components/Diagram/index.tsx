import React, {
  createContext,
  useContext,
  useId,
  useState,
  type ComponentType,
  type CSSProperties,
  type ReactNode,
  type SVGProps,
} from 'react';
import {Maximize2, Workflow, X} from 'lucide-react';
import {VirtualMachine} from '../Workspace/product';
import {connector} from './route';
import clsx from 'clsx';

import styles from './styles.module.css';

type RelationshipKind = 'primary' | 'asynchronous' | 'data' | 'control';
export type EdgeTone = 'default' | 'muted' | 'data' | 'success' | 'warning' | 'danger';
type NodeTone = 'default' | 'accent' | 'muted' | 'storage' | 'external' | 'source';
type CalloutTone = 'info' | 'warning' | 'danger';

interface DiagramContextValue {
  markerIds: Record<EdgeTone, string>;
  textScale: number;
  dotId: string;
}

const DiagramContext = createContext<DiagramContextValue | null>(null);

function useDiagram(): DiagramContextValue {
  const value = useContext(DiagramContext);
  if (!value) {
    throw new Error('Diagram primitives must be rendered inside ExplainerDiagram.');
  }
  return value;
}

export interface ExplainerDiagramProps {
  diagramId: string;
  title: string;
  description: string;
  caption: ReactNode;
  viewBox: string;
  children: ReactNode;
  className?: string;
  compact?: ReactNode;
  minWidth?: number;
  textScale?: number;
}

/**
 * Responsive, print-safe frame for art-directed documentation diagrams.
 *
 * Cards and routing points share an SVG coordinate system on screen and in print.
 */
export function ExplainerDiagram({
  diagramId,
  title,
  description,
  caption,
  viewBox,
  children,
  className,
  compact,
  minWidth = 900,
  textScale = 1,
}: ExplainerDiagramProps): React.JSX.Element {
  const [expanded, setExpanded] = useState(false);
  const plot = (
    <DiagramCanvas {...{title, description, viewBox, minWidth, textScale}}>{children}</DiagramCanvas>
  );
  return (
    <figure
      className={clsx(styles.figure, className)}
      data-diagram-explainer="true"
      data-diagram-id={diagramId}
    >
      <div className="diagram">
        <div className="figtitle">
          <Workflow size={17} />
          {title}
          <button
            type="button"
            className="tap"
            onClick={() => setExpanded(true)}
            aria-label="Expand diagram"
          >
            <Maximize2 size={16} />
          </button>
        </div>
        <div className={compact ? styles.adaptive : undefined}>
          {compact}
          {plot}
        </div>
        {expanded && (
          <dialog
            className="zoom"
            aria-label={title}
            ref={(el) => {
              if (el && !el.open) el.showModal();
            }}
            onClose={() => setExpanded(false)}
            onClick={(event) => {
              if (event.target === event.currentTarget) event.currentTarget.close();
            }}
          >
            <div className="figtitle">
              {title}
              <button
                type="button"
                className="tap"
                onClick={(e) => e.currentTarget.closest('dialog')?.close()}
                aria-label="Close diagram"
              >
                <X size={18} />
              </button>
            </div>
            {plot}
          </dialog>
        )}
      </div>
      <figcaption className={styles.caption}>{caption}</figcaption>
    </figure>
  );
}

// Each surface needs its own SVG marker and description IDs, including in the dialog.
function DiagramCanvas({
  title,
  description,
  viewBox,
  minWidth,
  textScale,
  children,
}: Required<
  Pick<
    ExplainerDiagramProps,
    'title' | 'description' | 'viewBox' | 'minWidth' | 'textScale' | 'children'
  >
>) {
  const reactId = useId().replace(/:/g, '');
  const dotId = reactId + '-dot';
  const descriptionId = `${reactId}-description`;
  const markerIds: DiagramContextValue['markerIds'] = {
    default: `${reactId}-arrow-default`,
    muted: `${reactId}-arrow-muted`,
    data: `${reactId}-arrow-data`,
    success: `${reactId}-arrow-success`,
    warning: `${reactId}-arrow-warning`,
    danger: `${reactId}-arrow-danger`,
  };
  const viewportStyle = {
    '--diagram-min-width': `${minWidth}px`,
    '--diagram-title-size': `${15.25 * textScale}px`,
    '--diagram-detail-size': `${13.4 * textScale}px`,
    '--diagram-callout-title-size': `${14 * textScale}px`,
  } as CSSProperties;

  return (
    <div
      className={styles.viewport}
      data-diagram-scroll="true"
      style={viewportStyle}
      tabIndex={0}
      aria-label={`Scrollable diagram: ${title}`}
    >
      <svg
        className={styles.canvas}
        viewBox={viewBox}
        role="img"
        aria-label={title}
        aria-describedby={descriptionId}
        preserveAspectRatio="xMidYMid meet"
      >
        <desc id={descriptionId}>{description}</desc>
        <defs>
          <marker
            id={dotId}
            markerUnits="userSpaceOnUse"
            markerWidth="8"
            markerHeight="8"
            refX="5"
            refY="4"
            orient="auto"
            viewBox="0 0 8 8"
          >
            <circle className={styles.pin} cx="4" cy="4" r="3.3" />
          </marker>
          {Object.entries(markerIds).map(([tone, id]) => (
            <marker
              id={id}
              key={id}
              className={styles[`marker${tone[0].toUpperCase()}${tone.slice(1)}`]}
              viewBox="0 0 10 10"
              refX="10"
              refY="5"
              markerWidth="7"
              markerHeight="7"
              orient="auto-start-reverse"
              markerUnits="strokeWidth"
            >
              <path d="M 0 0 L 10 5 L 0 10 z" />
            </marker>
          ))}
        </defs>
        <DiagramContext.Provider value={{markerIds, textScale, dotId}}>
          {children}
        </DiagramContext.Provider>
      </svg>
    </div>
  );
}

export interface DiagramNodeProps {
  x: number;
  y: number;
  width: number;
  height?: number;
  title: string;
  detail?: string | string[];
  icon?: ComponentType<SVGProps<SVGSVGElement>>;
  tone?: NodeTone;
  tile?: boolean;
  badge?: string;
}

export function DiagramNode({
  x,
  y,
  width,
  height = 66,
  title,
  detail,
  icon: Icon,
  tone = 'default',
  tile = false,
  badge,
}: DiagramNodeProps): React.JSX.Element {
  const {textScale} = useDiagram();
  const detailLines = detail ? (Array.isArray(detail) ? detail : [detail]) : [];
  // Keep the title and its detail lines centered as a unit, including on tall cards.
  const inset = Math.min(16, 12 * textScale);
  const iconSize = tile ? 21 : 20;
  const tileSize = 34;
  const center = x + width / 2;
  const middle = y + height / 2;
  const iconX = tile ? center : x + inset + tileSize / 2;
  const textX = tile ? center : x + inset + (Icon ? tileSize + 10 : 0);
  const gap = (detailLines.length > 1 ? 19 : 21) * textScale;
  const leading = 17 * textScale;
  const textHeight = detailLines.length ? gap + (detailLines.length - 1) * leading : 0;
  // Sibling tiles keep a common icon and title baseline across one- and two-line details.
  const iconY = tile ? y + height * 0.22 : middle;
  const titleY = tile ? iconY + 28 * textScale : middle - textHeight / 2 + 5 * textScale;
  const align = tile ? 'middle' : 'start';

  return (
    <g
      className={clsx(styles.node, styles[`node${tone[0].toUpperCase()}${tone.slice(1)}`])}
      data-diagram-node="true"
    >
      <rect className={styles.card} x={x} y={y} width={width} height={height} rx="12" />
      {Icon && (
        <g className={styles.glyph} aria-hidden="true">
          {!tile && (
            <rect
              x={iconX - tileSize / 2}
              y={middle - tileSize / 2}
              width={tileSize}
              height={tileSize}
              rx="9"
            />
          )}
          <Icon
            focusable="false"
            className={clsx(styles.nodeIcon, Icon === VirtualMachine && styles.vm)}
            height={iconSize}
            width={iconSize}
            x={iconX - iconSize / 2}
            y={iconY - iconSize / 2}
          />
        </g>
      )}
      <text className={styles.nodeTitle} x={textX} y={titleY} textAnchor={align}>
        {title}
      </text>
      {detailLines.length > 0 && (
        <text className={styles.nodeDetail} x={textX} y={titleY + gap} textAnchor={align}>
          {detailLines.map((line, index) => (
            <tspan key={index} x={textX} dy={index === 0 ? 0 : leading}>
              {line}
            </tspan>
          ))}
        </text>
      )}
      {badge && (
        <text className={styles.nodeBadge} x={x + width - 16} y={y + 27} textAnchor="end">
          {badge}
        </text>
      )}
    </g>
  );
}

type Geometry = {d: string; points?: never} | {points: Parameters<typeof connector>[0]; d?: never};

export type DiagramEdgeProps = Geometry & {
  kind?: RelationshipKind;
  directed?: boolean;
  bidirectional?: boolean;
  label?: string;
  labelX?: number;
  labelY?: number;
  labelWidth?: number;
  labelAnchor?: 'start' | 'middle' | 'end';
  tone?: EdgeTone;
  allowDetachedStart?: boolean;
  allowDetachedEnd?: boolean;
};

export function DiagramEdge({
  d,
  points,
  kind = 'primary',
  directed = true,
  bidirectional = false,
  label,
  labelX = 0,
  labelY = 0,
  labelWidth = 90,
  labelAnchor = 'middle',
  tone = 'default',
  allowDetachedStart = false,
  allowDetachedEnd = false,
}: DiagramEdgeProps): React.JSX.Element {
  const {markerIds, textScale, dotId} = useDiagram();
  const end = bidirectional || tone !== 'default' || kind !== 'primary' ? markerIds[tone] : dotId;
  const labelLeft =
    labelAnchor === 'middle'
      ? labelX - labelWidth / 2
      : labelAnchor === 'end'
        ? labelX - labelWidth
        : labelX;
  const labelHeight = 22 * textScale;

  return (
    <g
      className={clsx(
        styles.edge,
        styles[`edge${kind[0].toUpperCase()}${kind.slice(1)}`],
        styles[`edgeTone${tone[0].toUpperCase()}${tone.slice(1)}`],
      )}
      data-diagram-edge="true"
      data-edge-allow-detached-end={allowDetachedEnd ? 'true' : undefined}
      data-edge-allow-detached-start={allowDetachedStart ? 'true' : undefined}
    >
      <path
        data-diagram-edge-path="true"
        d={points ? connector(points) : d}
        markerStart={bidirectional ? `url(#${markerIds[tone]})` : undefined}
        markerEnd={directed ? `url(#${end})` : undefined}
      />
      {label && (
        <g className={styles.edgeLabel}>
          <rect
            x={labelLeft}
            y={labelY - 15 * textScale}
            width={labelWidth}
            height={labelHeight}
            rx="6"
          />
          <text x={labelX} y={labelY} textAnchor={labelAnchor}>
            {label}
          </text>
        </g>
      )}
    </g>
  );
}

export interface DiagramBoundaryProps {
  x: number;
  y: number;
  width: number;
  height: number;
  label: string;
  labelWidth?: number;
  kind?: 'logical' | 'network';
}

export function DiagramBoundary({
  x,
  y,
  width,
  height,
  label,
  labelWidth = 360,
  kind = 'logical',
}: DiagramBoundaryProps): React.JSX.Element {
  return (
    <g
      className={clsx(styles.boundary, kind === 'network' && styles.boundaryNetwork)}
      data-diagram-boundary="true"
    >
      <rect x={x} y={y} width={width} height={height} rx="13" />
      <rect
        className={styles.boundaryLabelBackground}
        x={x + 12}
        y={y + 9}
        width={Math.min(labelWidth, width - 24)}
        height="26"
        rx="6"
      />
      <text data-diagram-boundary-label="true" x={x + 18} y={y + 27}>
        {label}
      </text>
    </g>
  );
}

export interface DiagramSectionLabelProps {
  x: number;
  y: number;
  label: string;
  lineTo?: number;
}

export function DiagramSectionLabel({
  x,
  y,
  label,
  lineTo,
}: DiagramSectionLabelProps): React.JSX.Element {
  return (
    <g className={styles.sectionLabel} data-diagram-section-label="true">
      <text x={x} y={y}>
        {label}
      </text>
      {lineTo && <line x1={x} y1={y + 12} x2={lineTo} y2={y + 12} />}
    </g>
  );
}

export interface DiagramCalloutProps {
  x: number;
  y: number;
  width: number;
  height: number;
  title: string;
  detail?: string;
  tone?: CalloutTone;
}

export function DiagramCallout({
  x,
  y,
  width,
  height,
  title,
  detail,
  tone = 'info',
}: DiagramCalloutProps): React.JSX.Element {
  return (
    <g
      className={clsx(styles.callout, styles[`callout${tone[0].toUpperCase()}${tone.slice(1)}`])}
      data-diagram-callout="true"
    >
      <rect x={x} y={y} width={width} height={height} rx="11" />
      <text className={styles.calloutTitle} x={x + 18} y={y + 27}>
        {title}
      </text>
      {detail && (
        <text className={styles.calloutDetail} x={x + 18} y={y + 50}>
          {detail}
        </text>
      )}
    </g>
  );
}
