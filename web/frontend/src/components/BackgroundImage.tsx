import { useDesign } from '../contexts/DesignContext';

export function BackgroundImage() {
  const { bgImage, previewBg } = useDesign();
  // An unsaved pick wins, so the whole UI acts as the preview.
  const shown = previewBg ?? bgImage;

  if (!shown) return null;

  return (
    <>
      <div
        className="fixed inset-0 bg-cover bg-center bg-no-repeat pointer-events-none"
        style={{ backgroundImage: `url(${shown})`, zIndex: 0 }}
        aria-hidden="true"
      />
      <div
        className="fixed inset-0 pointer-events-none"
        style={{
          zIndex: 0,
          background: 'linear-gradient(to bottom, rgba(0,0,0,0.75) 0%, rgba(0,0,0,0.85) 50%, rgba(0,0,0,0.92) 100%)',
        }}
        aria-hidden="true"
      />
    </>
  );
}

