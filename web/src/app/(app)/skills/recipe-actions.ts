import { api } from '@/lib/api';

export async function actRunRecipeNow(id: string) {
  return await api.post('/api/app/skills/recipes/run-now', { id });
}

export async function actDeleteRecipe(id: string) {
  return await api.post('/api/app/skills/recipes/delete', { id });
}
