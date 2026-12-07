import { useState, useCallback } from 'react';
import type { StreamingTool, CostInfo } from '../lib/chatUtils';
import { useBufferedStreaming } from './useBufferedStreaming';

export function useStreamingState() {
  const {
    displayText: streamingText,
    appendText: appendStreamingText,
    setTextDirect: setStreamingText,
    reset: resetStreamingText,
  } = useBufferedStreaming();
  const [streamingTools, setStreamingTools] = useState<StreamingTool[]>([]);
  const [costInfo, setCostInfo] = useState<CostInfo | null>(null);

  const resetStreaming = useCallback(() => {
    resetStreamingText();
    setStreamingTools([]);
    setCostInfo(null);
  }, [resetStreamingText]);

  return {
    streamingText, setStreamingText, appendStreamingText,
    streamingTools, setStreamingTools,
    costInfo, setCostInfo,
    resetStreaming,
  };
}
