import {useState, type ComponentProps} from 'react';
import {createPortal} from 'react-dom';
import {Maximize2, X, ZoomIn, ZoomOut} from 'lucide-react';
import Img from '@theme/MDXComponents/Img';

export default function Screenshot(props: ComponentProps<typeof Img>) {
  const [open, setOpen] = useState(false);
  const [actualSize, setActualSize] = useState(false);
  if (!props.alt || !props.src) return <Img {...props} />;

  return (
    <>
      <button
        type="button"
        className="screen-preview"
        aria-label={'Expand image — ' + props.alt}
        aria-haspopup="dialog"
        onClick={() => setOpen(true)}
      >
        <Img {...props} />
        <span aria-hidden="true">
          <Maximize2 size={15} />
        </span>
      </button>
      {open &&
        createPortal(
          <dialog
            className="screen-viewer diagram"
            aria-label={props.alt}
            ref={(el) => {
              if (el && !el.open) el.showModal();
            }}
            onClose={() => {
              setOpen(false);
              setActualSize(false);
            }}
            onClick={(event) => {
              if (event.target === event.currentTarget) event.currentTarget.close();
            }}
          >
            <div className="figtitle">
              <span>{props.alt}</span>
              <button
                type="button"
                className="tap"
                aria-label={actualSize ? 'Fit image' : 'Actual size'}
                onClick={() => setActualSize(!actualSize)}
              >
                {actualSize ? <ZoomOut size={18} /> : <ZoomIn size={18} />}
              </button>
              <button
                type="button"
                className="tap"
                aria-label="Close image"
                onClick={(event) => event.currentTarget.closest('dialog')?.close()}
              >
                <X size={18} />
              </button>
            </div>
            <div className="screen-scroll" tabIndex={0}>
              <img className={actualSize ? 'actual-size' : ''} alt={props.alt} src={props.src} />
            </div>
          </dialog>,
          document.body,
        )}
    </>
  );
}
