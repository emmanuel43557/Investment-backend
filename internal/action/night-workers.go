package action

/* this workers are late night workers -- that is, fot the normal workers who has's finished there job in the one minute ticker will pass on the remaining jobs to night workers
then somehow take on new job. lets say there are 1000 jobs but the normal worker only worked on the first 500 jobs, it will pass on the remaining 500 jobs to to night worker
then concurrently take on new job but there will be a sync at a stage (remember most work are repeatedly worked on on the map with addictional tasks added or removed occassionally
so the worker who handed over remaining job to night worker will only work on new job of the ones he already worked on or lets say it wont work on the items that are handed over to night worker
because new valuues hasn't been added. until the night worker sends a signal that it is done will the regular worker work on the other pending job-- thats where the sync will happen)
*/