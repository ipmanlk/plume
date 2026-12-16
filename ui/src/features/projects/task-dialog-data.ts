export class TaskDialogDataCache {
  private loadedProjectId = "";
  private requestGeneration = 0;

  async load<T>(
    projectId: string,
    fetchData: () => Promise<T>,
  ): Promise<T | null> {
    if (!projectId || projectId === this.loadedProjectId) return null;
    const generation = ++this.requestGeneration;
    this.loadedProjectId = "";
    try {
      const data = await fetchData();
      if (generation !== this.requestGeneration) return null;
      this.loadedProjectId = projectId;
      return data;
    } catch {
      return null;
    }
  }
}
