import '../main';
import { startEmbedding } from './embed';
import { listening } from './runtime';

void listening('perf:open-capture').then(startEmbedding);
