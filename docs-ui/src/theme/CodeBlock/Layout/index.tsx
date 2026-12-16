import {useCodeBlockContext} from '@docusaurus/theme-common/internal';
import Container from '@theme/CodeBlock/Container';
import Content from '@theme/CodeBlock/Content';
import Buttons from '@theme/CodeBlock/Buttons';
import type {Props} from '@theme/CodeBlock/Layout';
import {FileCode2, Terminal} from 'lucide-react';
import clsx from 'clsx';

const names: Record<string, string> = {
  bash: 'Bash',
  sh: 'Shell',
  yaml: 'YAML',
  json: 'JSON',
  typescript: 'TypeScript',
  console: 'Output',
  powershell: 'PowerShell',
  text: 'Text',
  go: 'Go',
};
export default function CodeBlockLayout({className}: Props) {
  const {metadata} = useCodeBlockContext();
  const lang = metadata.language ?? 'text';
  const Icon = ['bash', 'sh', 'console', 'powershell', 'shell'].includes(lang)
    ? Terminal
    : FileCode2;
  return (
    <Container as="div" className={clsx(className, metadata.className, 'snippet')}>
      <div className="bar">
        <Icon size={16} />
        <span>{metadata.title ?? names[lang] ?? lang}</span>
        <Buttons className="code-tools" />
      </div>
      <Content />
    </Container>
  );
}
