<script lang="ts">
	// What a sealed event does and does not do, where the host chooses it. Keep
	// this in step with docs/SEALED.md, and promise nothing that is not there.
</script>

<div class="space-y-4 text-sm text-neutral-700">
	<p>
		Your browser locks the private parts before they leave this device. This server stores them but has no key to read
		them. Somebody who steals its database or a backup has none either, unless they guess your passphrase.
	</p>
	<div class="grid gap-4 sm:grid-cols-2">
		<div class="rounded-md bg-success-light p-4">
			<h3 class="font-semibold text-neutral-900">Locked</h3>
			<p class="mt-1">
				Place, description and end time. Your guests' names and answers, how many people come, their diets, contacts and
				messages.
			</p>
		</div>
		<div class="rounded-md bg-warning-light p-4">
			<h3 class="font-semibold text-neutral-900">Readable for this server</h3>
			<p class="mt-1">
				The title, the date, the answer deadline and when everything is deleted. That it is your event. When somebody opens the invitation or answers,
				from which network address, and roughly how many answers there are.
			</p>
		</div>
	</div>
	<div>
		<h3 class="font-semibold text-neutral-900">What a dishonest server can still do</h3>
		<ul class="mt-1 list-disc space-y-1 pl-5">
			<li>
				Send altered page code, or send guests to another page, and so learn what you or they type. Your browser gets this page from the server each
				time, so the locks help against theft and curious looks, not against an operator who sets out to cheat you.
			</li>
			<li>
				Hold back or delete answers, or show an older version of them or of the invitation. A browser warns about this only if
				it has seen the newer one.
			</li>
		</ul>
	</div>
	<div>
		<h3 class="font-semibold text-neutral-900">What is up to you</h3>
		<ul class="mt-1 list-disc space-y-1 pl-5">
			<li>
				Everybody who has the invitation link can read the place and the description, and can answer. That includes the
				person who runs this server, if they are invited, and the email or chat service that carries the link.
			</li>
			<li>
				If you lose both your passphrase and your recovery code, nobody can open the guest list any more. Signing in does not
				help, and the operator cannot help either.
			</li>
		</ul>
	</div>
	<p>
		<strong class="font-semibold text-neutral-900">Not in sealed events:</strong> email, text messages, reminders, a guest limit
		or waitlist, your own questions, comments, co-hosts, webhooks, calendar files, series, the seating plan, invitation designs
		and link previews. Most of them need a server that can read the guest list.
	</p>
</div>
