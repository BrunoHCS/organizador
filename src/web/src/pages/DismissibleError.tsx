type DismissibleErrorProps = {
  message: string;
  onDismiss: () => void;
  className?: string;
};

export function DismissibleError({ message, onDismiss, className = '' }: DismissibleErrorProps) {
  if (!message) return null;
  return (
    <div className={'dismissible-error ' + className} role="alert">
      <span>{message}</span>
      <button type="button" onClick={onDismiss} aria-label="Fechar mensagem de erro" title="Fechar">×</button>
    </div>
  );
}
